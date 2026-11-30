package terminal

import (
	"bytes"
	"testing"
)

func TestAgentOutputFilterHandlesSplitProtocolMarkers(t *testing.T) {
	source := "source '/tmp/.velin-agent-test.sh'"
	protocol := NewAgentCommandProtocol(
		source,
		"printf 'hello\\n'",
		"__VELIN_AGENT_TEST_BEGIN__",
		"__VELIN_AGENT_TEST_END__",
		"__VELIN_AGENT_TEST_DONE__",
	)
	filter := NewAgentOutputFilter(protocol)
	chunks := []string{
		"prompt $ " + source[:13],
		source[13:] + "\r\n__VELIN_AGENT_TEST_BE",
		"GIN__\r\nhello\r\nliteral __VELIN_AGENT_TEST_END__ text\r\n",
		"__VELIN_AGENT_TEST_EN",
		"D__:0\r\n__VELIN_AGENT_TEST_DO",
		"NE__\r\nnext prompt $ ",
	}
	var visible bytes.Buffer
	for _, chunk := range chunks {
		visible.Write(filter.Filter([]byte(chunk)))
	}

	got := visible.String()
	want := "printf 'hello\\n'\r\nhello\r\nliteral __VELIN_AGENT_TEST_END__ text\r\nnext prompt $ "
	if got != want {
		t.Fatalf("visible=%q\nwant=%q", got, want)
	}
	if !filter.Done() {
		t.Fatal("filter did not complete after DONE marker")
	}
	if got := string(filter.Filter([]byte("ordinary output"))); got != "ordinary output" {
		t.Fatalf("completed filter changed output: %q", got)
	}
}

func TestAgentOutputFilterRequiresRandomizedMarkers(t *testing.T) {
	if newTerminalOutputRedactor(NewAgentCommandProtocol("source x", "x", "BEGIN", "END", "DONE")) != nil {
		t.Fatal("short protocol markers must be rejected")
	}
}
