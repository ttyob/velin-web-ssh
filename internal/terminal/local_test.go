package terminal

import (
	"errors"
	"reflect"
	"testing"
)

func TestLocalShellDetection(t *testing.T) {
	for _, tc := range []struct {
		os        string
		available map[string]string
		env       string
		want      string
		args      []string
	}{
		{"windows", map[string]string{"pwsh.exe": "C:/pwsh.exe", "cmd.exe": "C:/cmd.exe"}, "", "C:/pwsh.exe", []string{"-NoLogo", "-NoExit"}},
		{"windows", map[string]string{"powershell.exe": "C:/powershell.exe"}, "", "C:/powershell.exe", []string{"-NoLogo", "-NoExit"}},
		{"windows", map[string]string{"cmd.exe": "C:/cmd.exe"}, "", "C:/cmd.exe", []string{"/Q", "/K", "chcp 65001>nul"}},
		{"linux", map[string]string{"/bin/zsh": "/bin/zsh", "bash": "/bin/bash"}, "/bin/zsh", "/bin/zsh", []string{"-l"}},
		{"linux", map[string]string{"sh": "/bin/sh"}, "/missing", "/bin/sh", []string{"-l"}},
	} {
		t.Run(tc.os+tc.want, func(t *testing.T) {
			shell, args, err := localShell(tc.os, func(name string) (string, error) {
				if p, ok := tc.available[name]; ok {
					return p, nil
				}
				return "", errors.New("missing")
			}, func(string) string { return tc.env })
			if err != nil || shell != tc.want || !reflect.DeepEqual(args, tc.args) {
				t.Fatalf("got %q %q %v", shell, args, err)
			}
		})
	}
}
