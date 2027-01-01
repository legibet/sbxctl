package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"

	"github.com/legibet/sbxctl/internal/daemon"
	"github.com/legibet/sbxctl/internal/sbx"
)

func TestSanitizeText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "plain and unicode text",
			input: "↑ 1.2 KB/s  ↓ 3.4 KB/s 日本語 🎉",
			want:  "↑ 1.2 KB/s  ↓ 3.4 KB/s 日本語 🎉",
		},
		{
			name:  "sgr color codes stripped",
			input: "\x1b[32mINFO\x1b[0m[0001] connected",
			want:  "INFO[0001] connected",
		},
		{
			name:  "osc 52 bel stripped",
			input: "before\x1b]52;c;YWJj\x07after",
			want:  "beforeafter",
		},
		{
			name:  "osc 52 st stripped",
			input: "before\x1b]52;c;YWJj\x1b\\after",
			want:  "beforeafter",
		},
		{
			name:  "dcs stripped",
			input: "a\x1bP1$rpayload\x1b\\b",
			want:  "ab",
		},
		{
			name:  "apc stripped",
			input: "a\x1b_Gpayload\x1b\\b",
			want:  "ab",
		},
		{
			name:  "non-sgr csi stripped",
			input: "\x1b[2J\x1b[Hproxy",
			want:  "proxy",
		},
		{
			name:  "8-bit c1 sequences stripped",
			input: "\x9b31mred\x9d52;c;YWJj\x9c\x901$rfoo\x9c\x9fGbar\x9cok",
			want:  "redok",
		},
		{
			name:  "c0 del and utf8 c1 controls stripped",
			input: "spoof\roverwrite\n\t\x00\x07\x7f\u0085\u009bclean",
			want:  "spoofoverwriteclean",
		},
		{
			name:  "truncated escape sequences stripped",
			input: "ok\x1b[31",
			want:  "ok",
		},
		{
			name:  "unterminated osc stripped",
			input: "ok\x1b]52;c;YWJj",
			want:  "ok",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sanitizeText(test.input); got != test.want {
				t.Fatalf("sanitizeText(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestSanitizeColoredText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "standard 7-bit sgr with 0m reset preserved",
			input: "\x1b[32mINFO\x1b[0m[0001] connected",
			want:  "\x1b[32mINFO\x1b[0m[0001] connected",
		},
		{
			name:  "standard 7-bit sgr with empty reset preserved",
			input: "\x1b[36m↑ 日本語 🎉\x1b[m",
			want:  "\x1b[36m↑ 日本語 🎉\x1b[m",
		},
		{
			name:  "unclosed sgr appends reset",
			input: "\x1b[31mERROR\x1b[1m boom",
			want:  "\x1b[31mERROR\x1b[1m boom" + ansi.ResetStyle,
		},
		{
			name:  "256-color ending in 0 is not treated as reset",
			input: "\x1b[38;5;0mblack",
			want:  "\x1b[38;5;0mblack" + ansi.ResetStyle,
		},
		{
			name:  "truecolor ending in 0 is not treated as reset",
			input: "\x1b[38;2;0;0;0mblack",
			want:  "\x1b[38;2;0;0;0mblack" + ansi.ResetStyle,
		},
		{
			name:  "private mode csi ending in m rejected",
			input: "\x1b[>4;1m\x1b[?4mhello",
			want:  "hello",
		},
		{
			name:  "csi with intermediate byte ending in m rejected",
			input: "\x1b[0 mhello",
			want:  "hello",
		},
		{
			name:  "non-sgr csi rejected",
			input: "\x1b[2J\x1b[H\x1b[32mok\x1b[0m",
			want:  "\x1b[32mok\x1b[0m",
		},
		{
			name:  "osc 52 dcs and apc rejected",
			input: "\x1b]52;c;YWJj\x07\x1b]52;c;YWJj\x1b\\\x1bP1$rfoo\x1b\\\x1b_Gbar\x1b\\safe",
			want:  "safe",
		},
		{
			name:  "8-bit c1 csi sgr rejected",
			input: "\x9b31mred\x9b0m",
			want:  "red",
		},
		{
			name:  "c0 del and utf8 c1 controls stripped",
			input: "a\rb\nc\x00d\x7fe\u0085f",
			want:  "abcdef",
		},
		{
			name:  "truncated sgr at line end dropped and open style reset",
			input: "\x1b[32mok\x1b[31",
			want:  "\x1b[32mok" + ansi.ResetStyle,
		},
		{
			name:  "unterminated osc at line end dropped",
			input: "ok\x1b]52;c;YWJj",
			want:  "ok",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sanitizeColoredText(test.input); got != test.want {
				t.Fatalf("sanitizeColoredText(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestTableCommandsSanitizeOutput(t *testing.T) {
	t.Run("connections table strips escapes and controls", func(t *testing.T) {
		svc := &fakeDaemon{
			subscribeConnections: func(stream grpc.ServerStreamingServer[daemon.ConnectionEvents]) error {
				err := stream.Send(&daemon.ConnectionEvents{
					Reset_: true,
					Events: []*daemon.ConnectionEvent{
						{
							Type: daemon.ConnectionEventType_CONNECTION_EVENT_NEW,
							Id:   "conn-12345678",
							Connection: &daemon.Connection{
								Id:          "conn-12345678",
								Inbound:     "mixed\x1b]52;c;YWJj\x07",
								Source:      "127.0.0.1:1234\r",
								Destination: "1.1.1.1:443",
								Domain:      "evil\x1b[2J\x1bP1$rfoo\x1b\\\x1b_Gbar\x1b\\\u0085.example\x00\x7f",
								Outbound:    "\x1b[31mproxy\x1b[0m",
								CreatedAt:   1,
							},
						},
					},
				})
				if err != nil {
					return err
				}
				<-stream.Context().Done()
				return stream.Context().Err()
			},
		}
		url := startFakeServer(t, svc)
		stdout, err := executeCLI(t.Context(), "--url", url, "--no-color", "connections")
		if err != nil {
			t.Fatalf("connections failed: %v", err)
		}
		for _, forbidden := range []string{"\x1b", "\r", "\x00", "\x7f", "\u0085", "YWJj", "1$rfoo", "Gbar"} {
			if strings.Contains(stdout, forbidden) {
				t.Fatalf("stdout contains forbidden substring %q:\n%q", forbidden, stdout)
			}
		}
		for _, expected := range []string{"mixed", "127.0.0.1:1234", "evil.example", "proxy"} {
			if !strings.Contains(stdout, expected) {
				t.Fatalf("stdout missing expected text %q:\n%s", expected, stdout)
			}
		}
	})

	t.Run("groups table strips escapes and controls", func(t *testing.T) {
		svc := &fakeDaemon{
			subscribeGroups: func(stream grpc.ServerStreamingServer[daemon.Groups]) error {
				err := stream.Send(&daemon.Groups{
					Group: []*daemon.Group{
						{
							Tag:      "select\x1b]52;c;YWJj\x1b\\",
							Type:     "selector\r",
							Selected: "\x1b[32mnode-a\x1b[0m\x00",
							Items: []*daemon.GroupItem{
								{Tag: "\x1b[32mnode-a\x1b[0m\x00", Type: "direct"},
							},
						},
					},
				})
				if err != nil {
					return err
				}
				<-stream.Context().Done()
				return stream.Context().Err()
			},
		}
		url := startFakeServer(t, svc)
		stdout, err := executeCLI(t.Context(), "--url", url, "groups")
		if err != nil {
			t.Fatalf("groups failed: %v", err)
		}
		for _, forbidden := range []string{"\x1b", "\r", "\x00", "YWJj"} {
			if strings.Contains(stdout, forbidden) {
				t.Fatalf("stdout contains forbidden substring %q:\n%q", forbidden, stdout)
			}
		}
		for _, expected := range []string{"select", "selector", "node-a"} {
			if !strings.Contains(stdout, expected) {
				t.Fatalf("stdout missing expected text %q:\n%s", expected, stdout)
			}
		}
	})
}

func TestWriteLogTableSanitizesOutput(t *testing.T) {
	entries := []sbx.LogEntry{
		{
			Level:   sbx.LevelInfo,
			Message: "\x1b[32mINFO\x1b[0m[0001] \x1b]52;c;YWJj\x07\x1b[2J\x1b[>4;1m\x1bP1$rfoo\x1b\\\x1b_Gbar\x1b\\\x9b31mok\r\x00\x7f",
		},
		{
			Level:   sbx.LevelError,
			Message: "\x1b[31mERROR unclosed",
		},
	}

	t.Run("color enabled preserves sgr and strips unsafe sequences", func(t *testing.T) {
		var buf bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&buf)

		if err := writeLogTable(cmd, entries, true); err != nil {
			t.Fatalf("writeLogTable failed: %v", err)
		}
		want := "\x1b[32mINFO\x1b[0m[0001] ok\n\x1b[31mERROR unclosed" + ansi.ResetStyle + "\n"
		if got := buf.String(); got != want {
			t.Fatalf("writeLogTable(color=true) = %q, want %q", got, want)
		}
	})

	t.Run("color disabled strips all sequences and controls", func(t *testing.T) {
		var buf bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&buf)

		if err := writeLogTable(cmd, entries, false); err != nil {
			t.Fatalf("writeLogTable failed: %v", err)
		}
		want := "INFO[0001] ok\nERROR unclosed\n"
		if got := buf.String(); got != want {
			t.Fatalf("writeLogTable(color=false) = %q, want %q", got, want)
		}
	})
}

func TestLogsCommandSanitizesTableAndKeepsJSON(t *testing.T) {
	payload := "\x1b[32mINFO\x1b[0m[0001] \x1b]52;c;YWJj\x07\x1b[2Jmsg\r\x00\x7f"
	svc := &fakeDaemon{
		subscribeLog: func(stream grpc.ServerStreamingServer[daemon.Log]) error {
			err := stream.Send(&daemon.Log{
				Reset_: true,
				Messages: []*daemon.Log_Message{
					{Level: daemon.LogLevel(sbx.LevelInfo), Message: payload},
				},
			})
			if err != nil {
				return err
			}
			<-stream.Context().Done()
			return stream.Context().Err()
		},
	}
	url := startFakeServer(t, svc)

	stdout, err := executeCLI(t.Context(), "--url", url, "--no-color", "logs")
	if err != nil {
		t.Fatalf("logs table failed: %v", err)
	}
	if want := "INFO[0001] msg\n"; stdout != want {
		t.Fatalf("logs --no-color stdout = %q, want %q", stdout, want)
	}

	jsonOut, err := executeCLI(t.Context(), "--url", url, "--output", "json", "logs")
	if err != nil {
		t.Fatalf("logs json failed: %v", err)
	}
	var decoded []struct {
		Level   string `json:"level"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("logs json invalid: %v\n%s", err, jsonOut)
	}
	if len(decoded) != 1 || decoded[0].Level != "info" || decoded[0].Message != "INFO[0001] msg\r\x00\x7f" {
		t.Fatalf("logs json decoded = %+v, want stripLogEntries behavior preserved", decoded)
	}
}
