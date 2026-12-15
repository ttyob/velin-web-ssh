package tsnetbridge

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/tsnet"
)

// Node is the mobile boundary for one userspace Tailscale node. All traffic
// remains inside this process; Android VPN permission and system-wide routing
// are not required.
type Node struct {
	mu         sync.Mutex
	server     *tsnet.Server
	listener   net.Listener
	proxyToken string
}

type statusResult struct {
	State   string   `json:"state"`
	AuthURL string   `json:"authUrl,omitempty"`
	IPs     []string `json:"ips,omitempty"`
	Health  []string `json:"health,omitempty"`
	Error   string   `json:"error,omitempty"`
}

func Start(dataDir, hostname, controlURL, authKey string) (*Node, error) {
	if dataDir == "" {
		return nil, errors.New("Tailnet 状态目录为空")
	}
	// tsnet.Server.Dir only configures the node's state and its own logger.
	// NewLocalBackend also creates Android's socket-statistics logger, which
	// independently calls logpolicy.LogsDir. Android has no writable system
	// state directory, HOME, working directory or /tmp fallback, so leaving
	// TS_LOGS_DIR unset makes that call panic and abort the entire app.
	logsDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		return nil, fmt.Errorf("创建 Android Tailnet 日志目录失败: %w", err)
	}
	if err := os.Setenv("TS_LOGS_DIR", logsDir); err != nil {
		return nil, fmt.Errorf("配置 Android Tailnet 日志目录失败: %w", err)
	}
	if hostname == "" {
		hostname = "jeex-android"
	}
	server := &tsnet.Server{
		Dir:        dataDir,
		Hostname:   hostname,
		ControlURL: controlURL,
		AuthKey:    authKey,
	}
	if err := server.Start(); err != nil {
		_ = server.Close()
		return nil, fmt.Errorf("启动 Android Tailnet 节点失败: %w", err)
	}
	return &Node{server: server}, nil
}

// NetworkChanged forwards Android ConnectivityManager changes into tsnet's
// userspace network monitor. interfaces is a JSON array supplied by Kotlin.
func (n *Node) NetworkChanged(interfaceName, interfaces string) {
	n.networkChanged(interfaceName, interfaces)
}

// SetAndroidNetwork supplies the bootstrap interfaces before tsnet starts.
func SetAndroidNetwork(interfaceName, interfaces string) {
	setAndroidNetwork(interfaces, interfaceName)
}

func (n *Node) StartProxy(proxyToken string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.server == nil {
		return "", errors.New("Tailnet 节点未运行")
	}
	if n.listener != nil {
		return n.listener.Addr().String(), nil
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("启动 Tailnet 本地代理失败: %w", err)
	}
	n.proxyToken = proxyToken
	n.listener = listener
	go n.accept(listener)
	return listener.Addr().String(), nil
}

func (n *Node) StatusJSON() string {
	n.mu.Lock()
	server := n.server
	n.mu.Unlock()
	if server == nil {
		value, _ := json.Marshal(statusResult{State: "Stopped"})
		return string(value)
	}
	client, err := server.LocalClient()
	if err != nil {
		value, _ := json.Marshal(statusResult{State: "Error", Error: err.Error()})
		return string(value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	status, err := client.Status(ctx)
	if err != nil {
		value, _ := json.Marshal(statusResult{State: "Error", Error: err.Error()})
		return string(value)
	}
	result := statusResult{State: status.BackendState, AuthURL: status.AuthURL, Health: status.Health}
	for _, address := range status.TailscaleIPs {
		result.IPs = append(result.IPs, address.String())
	}
	value, _ := json.Marshal(result)
	return string(value)
}

func (n *Node) Close() error {
	n.mu.Lock()
	listener, server := n.listener, n.server
	n.listener, n.server = nil, nil
	n.mu.Unlock()
	if listener != nil {
		_ = listener.Close()
	}
	if server != nil {
		return server.Close()
	}
	return nil
}

func (n *Node) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.server == nil {
		return "stopped"
	}
	return fmt.Sprintf("running proxy=%v", n.listener != nil)
}

func (n *Node) accept(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		go n.handle(connection)
	}
}

func (n *Node) handle(connection net.Conn) {
	defer connection.Close()
	request, err := http.ReadRequest(bufio.NewReader(connection))
	if err != nil {
		return
	}
	n.mu.Lock()
	expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("jeex:"+n.proxyToken))
	n.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(request.Header.Get("Proxy-Authorization")), []byte(expected)) != 1 {
		_, _ = io.WriteString(connection, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"Jeex Tailnet\"\r\nConnection: close\r\n\r\n")
		return
	}
	n.mu.Lock()
	server := n.server
	n.mu.Unlock()
	if server == nil {
		return
	}
	target := request.URL.Host
	defaultPort := "80"
	if request.Method == http.MethodConnect {
		target = request.Host
		defaultPort = "443"
	}
	if target == "" {
		return
	}
	if _, _, err := net.SplitHostPort(target); err != nil {
		target = net.JoinHostPort(target, defaultPort)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	remote, err := server.Dial(ctx, "tcp", target)
	cancel()
	if err != nil {
		_, _ = io.WriteString(connection, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
		return
	}
	defer remote.Close()
	if request.Method == http.MethodConnect {
		if _, err := io.WriteString(connection, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		copyBoth(connection, remote)
		return
	}
	if err := request.Write(remote); err != nil {
		return
	}
	copyBoth(connection, remote)
}

func copyBoth(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(a, b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(b, a); done <- struct{}{} }()
	<-done
	_ = a.SetDeadline(time.Now())
	_ = b.SetDeadline(time.Now())
	<-done
}
