package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteWorkspaceSearchCommands(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "rg"
		if fallback {
			name = "python"
		}
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath(name + map[bool]string{true: "3", false: ""}[fallback]); err != nil {
				t.Skip(err)
			}
			root := filepath.Join(t.TempDir(), "project ' $(touch injected)")
			os.MkdirAll(filepath.Join(root, "build"), 0700)
			run := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git: %v %s", err, out)
				}
			}
			run("init", "-q")
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(".gitignore", "ignored.txt\n")
			write("main.ts", "汉字😀 Needle 中文\n"+strings.Repeat("needle\n", 1100))
			write("build/source.ts", "needle\n")
			write("large.ts", strings.Repeat("x", (2<<20)+1)+"\nneedle\n")
			write("ignored.txt", "needle\n")
			write(".hidden", "needle\n")
			write("binary", "\x00needle")
			os.Symlink("main.ts", filepath.Join(root, "linked.ts"))
			in := workspaceStreamInput{workspaceSearchInput: workspaceSearchInput{Root: root, Query: "needle"}}
			environment := os.Environ()
			if fallback {
				bin := t.TempDir()
				for _, tool := range []string{"python3", "git"} {
					p, err := exec.LookPath(tool)
					if err != nil {
						t.Skip(err)
					}
					os.Symlink(p, filepath.Join(bin, tool))
				}
				environment = append(environment, "PATH="+bin)
			}
			search := func(in workspaceStreamInput) ([]workspaceMatch, error) {
				t.Helper()
				cmd := exec.Command("/bin/sh", "-c", workspaceSearchCommand(in))
				cmd.Env = environment
				var stderr strings.Builder
				cmd.Stderr = &stderr
				out, err := cmd.Output()
				if err != nil {
					if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
						return nil, nil
					}
					t.Log(stderr.String())
					return nil, err
				}
				matches := []workspaceMatch{}
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					var event rgSearchEvent
					if e := json.Unmarshal([]byte(line), &event); e != nil {
						t.Fatal(e)
					}
					if event.Type == "match" {
						for i := range event.Data.Submatches {
							if match, ok := streamWorkspaceMatch(root, event, i); ok {
								matches = append(matches, match)
							}
						}
					}
				}
				return matches, nil
			}
			matches, err := search(in)
			if err != nil || len(matches) != 1103 {
				t.Fatalf("expected full search including build and >2MiB file: count=%d err=%v", len(matches), err)
			}
			for _, match := range matches {
				if strings.HasSuffix(match.Path, "main.ts") && match.Line == 1 {
					if match.Column != 6 || match.Start != 5 || match.End != 11 {
						t.Fatalf("UTF16: %+v", match)
					}
				}
				if strings.HasSuffix(match.Path, "linked.ts") {
					t.Fatal("followed symlink")
				}
			}
			in.Hidden = true
			in.IncludeIgnored = true
			matches, err = search(in)
			if err != nil || len(matches) != 1105 {
				t.Fatalf("hidden/ignored: %d %v", len(matches), err)
			}
			in.Include = "**/*.ts"
			in.Exclude = "build/**,large.ts"
			matches, err = search(in)
			if err != nil || len(matches) != 1101 {
				t.Fatalf("filters: %d %v", len(matches), err)
			}
			in.Query = "["
			in.Regex = true
			if _, err = search(in); err == nil {
				t.Fatal("invalid regex accepted")
			}
			in.Regex = false
			in.Query = "$(touch injected)' ; echo unsafe"
			if _, err = search(in); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(root, "injected")); !os.IsNotExist(err) {
				t.Fatal("shell injection")
			}
		})
	}
}
