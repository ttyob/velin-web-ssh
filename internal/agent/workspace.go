package agent

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
)

const WorkspaceFilesMaxBytes = 4 << 20

// WorkspaceFiles returns tracked and untracked, non-ignored paths below root.
// Git evaluates all nested .gitignore files on the host, including negation rules.
func (m *Manager) WorkspaceFiles(ctx context.Context, userID, hostID, root string, limit int) ([]string, bool, error) {
	root = strings.TrimSpace(root)
	if !path.IsAbs(root) || len(root) > 4096 || strings.ContainsRune(root, 0) {
		return nil, false, errors.New("invalid workspace path")
	}
	if limit <= 0 {
		limit = 20000
	}
	if limit > 100000 {
		limit = 100000
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return nil, false, err
	}
	prefix := "git -C " + shellQuote(root) + " "
	_, err = conn.run(ctx, prefix+"rev-parse --show-toplevel")
	if err != nil {
		return nil, false, errors.New("workspace is not a Git repository")
	}
	subdir, err := conn.run(ctx, prefix+"rev-parse --show-prefix")
	if err != nil {
		return nil, false, err
	}
	subdir = strings.TrimSpace(subdir)
	// Run from the repository top level and filter with --full-name. Running in
	// the nested directory would make ls-files emit paths relative to that
	// directory while rev-parse --show-prefix would strip them a second time.
	topLevel, err := conn.run(ctx, prefix+"rev-parse --show-toplevel")
	if err != nil {
		return nil, false, err
	}
	topLevel = strings.TrimSpace(topLevel)
	output, err := conn.run(ctx, "git -C "+shellQuote(topLevel)+" ls-files -z --full-name --cached --others --exclude-standard")
	if err != nil {
		return nil, false, err
	}
	if len(output) > WorkspaceFilesMaxBytes {
		output = output[:WorkspaceFilesMaxBytes]
		if cut := strings.LastIndexByte(output, 0); cut >= 0 {
			output = output[:cut+1]
		}
	}
	seen := make(map[string]struct{})
	files := make([]string, 0, min(limit, 4096))
	limited := false
	for _, file := range strings.Split(output, "\x00") {
		if file == "" || strings.ContainsRune(file, 0) {
			continue
		}
		if subdir != "" {
			if !strings.HasPrefix(file, subdir) {
				continue
			}
			file = strings.TrimPrefix(file, subdir)
		}
		if file == "" || path.IsAbs(file) || path.Clean(file) != file || strings.HasPrefix(file, "../") || strings.Contains("/"+file+"/", "/.git/") {
			continue
		}
		if workspaceIgnoredPath(file) {
			continue
		}
		if _, exists := seen[file]; exists {
			continue
		}
		if len(files) >= limit {
			limited = true
			break
		}
		seen[file] = struct{}{}
		files = append(files, file)
	}
	sort.Strings(files)
	if len(output) >= WorkspaceFilesMaxBytes {
		limited = true
	}
	return files, limited, nil
}

func workspaceIgnoredPath(file string) bool {
	ignored := map[string]bool{"node_modules": true, "vendor": true, ".venv": true, "__pycache__": true, "dist": true, "build": true, ".next": true, "target": true, ".cache": true, "coverage": true}
	for _, part := range strings.Split(file, "/") {
		if ignored[part] {
			return true
		}
	}
	return false
}
