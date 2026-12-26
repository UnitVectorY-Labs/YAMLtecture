package configuration

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestIgnoreMatcher(t *testing.T) {
	tests := []struct {
		name    string
		content string
		cases   []struct {
			path  string
			isDir bool
			want  bool
		}
	}{
		{
			name:    "empty and comments and blank lines",
			content: "# full comment\n\n   \n# another comment\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "a.yaml", isDir: false, want: false},
				{path: "# full comment", isDir: false, want: false},
			},
		},
		{
			name:    "exact match and CRLF line endings",
			content: "ignored.yaml\r\nother.yaml   \r\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "ignored.yaml", isDir: false, want: true},
				{path: "sub/ignored.yaml", isDir: false, want: true},
				{path: "other.yaml", isDir: false, want: true},
				{path: "included.yaml", isDir: false, want: false},
				{path: "./ignored.yaml", isDir: false, want: true},
				{path: "", isDir: false, want: false},
				{path: ".", isDir: true, want: false},
			},
		},
		{
			name:    "wildcards and character classes",
			content: "temp-*.yaml\nfile-?.yaml\nnode-[a-c].yaml\nnot-[!0-9].yaml\nnotcaret-[^0-9].yaml\nlit-[]a].yaml\ndash-[a-].yaml\nesc-[a\\-z].yaml\nunclosed-[abc.yaml\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "temp-1.yaml", isDir: false, want: true},
				{path: "temp-draft.yaml", isDir: false, want: true},
				{path: "temp-.yaml", isDir: false, want: true},
				{path: "other.yaml", isDir: false, want: false},
				{path: "file-1.yaml", isDir: false, want: true},
				{path: "file-12.yaml", isDir: false, want: false},
				{path: "node-b.yaml", isDir: false, want: true},
				{path: "node-d.yaml", isDir: false, want: false},
				{path: "not-a.yaml", isDir: false, want: true},
				{path: "not-5.yaml", isDir: false, want: false},
				{path: "notcaret-x.yaml", isDir: false, want: true},
				{path: "notcaret-9.yaml", isDir: false, want: false},
				{path: "lit-].yaml", isDir: false, want: true},
				{path: "lit-a.yaml", isDir: false, want: true},
				{path: "lit-b.yaml", isDir: false, want: false},
				{path: "dash--.yaml", isDir: false, want: true},
				{path: "dash-a.yaml", isDir: false, want: true},
				{path: "dash-b.yaml", isDir: false, want: false},
				{path: "esc--.yaml", isDir: false, want: true},
				{path: "esc-b.yaml", isDir: false, want: false},
				{path: "unclosed-[abc.yaml", isDir: false, want: false},
			},
		},
		{
			name:    "negation and last match wins",
			content: "*.yaml\n!keep.yaml\n!reignore.yaml\nreignore.yaml\n!\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "drop.yaml", isDir: false, want: true},
				{path: "keep.yaml", isDir: false, want: false},
				{path: "reignore.yaml", isDir: false, want: true},
			},
		},
		{
			name:    "escaped characters and trailing spaces",
			content: "\\#hash.yaml\n\\!bang.yaml\nspace\\ .yaml\ntrailing\\   \nbs\\\\ \nstar\\*.yaml\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "#hash.yaml", isDir: false, want: true},
				{path: "!bang.yaml", isDir: false, want: true},
				{path: "space .yaml", isDir: false, want: true},
				{path: "trailing ", isDir: false, want: true},
				{path: "trailing", isDir: false, want: false},
				{path: "bs\\", isDir: false, want: true},
				{path: "bs\\ ", isDir: false, want: false},
				{path: "star*.yaml", isDir: false, want: true},
				{path: "starX.yaml", isDir: false, want: false},
			},
		},
		{
			name:    "anchored paths and directory only rules",
			content: "/root-only.yaml\nsub/nested.yaml\ndir-only.yaml/\n/anchored-dir/\n/\n!/\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "root-only.yaml", isDir: false, want: true},
				{path: "sub/root-only.yaml", isDir: false, want: false},
				{path: "nested.yaml", isDir: false, want: false},
				{path: "sub/nested.yaml", isDir: false, want: true},
				{path: "a/sub/nested.yaml", isDir: false, want: false},
				{path: "dir-only.yaml", isDir: false, want: false},
				{path: "dir-only.yaml", isDir: true, want: true},
				{path: "sub/dir-only.yaml", isDir: true, want: true},
				{path: "anchored-dir", isDir: true, want: true},
				{path: "anchored-dir", isDir: false, want: false},
				{path: "sub/anchored-dir", isDir: true, want: false},
			},
		},
		{
			name:    "double star patterns",
			content: "**/deep.yaml\na/**/b.yaml\ninside/**\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "deep.yaml", isDir: false, want: true},
				{path: "x/deep.yaml", isDir: false, want: true},
				{path: "x/y/deep.yaml", isDir: false, want: true},
				{path: "a/b.yaml", isDir: false, want: true},
				{path: "a/x/b.yaml", isDir: false, want: true},
				{path: "a/x/y/b.yaml", isDir: false, want: true},
				{path: "inside", isDir: true, want: false},
				{path: "inside/a.yaml", isDir: false, want: true},
				{path: "inside/x/a.yaml", isDir: false, want: true},
			},
		},
		{
			name:    "parent directory exclusion blocks re-inclusion",
			content: "blocked/\n!blocked/keep.yaml\nopen/*\n!open/keep.yaml\n",
			cases: []struct {
				path  string
				isDir bool
				want  bool
			}{
				{path: "blocked/keep.yaml", isDir: false, want: true},
				{path: "open/drop.yaml", isDir: false, want: true},
				{path: "open/keep.yaml", isDir: false, want: false},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			matcher := parseIgnore(tc.content)
			for _, c := range tc.cases {
				got := matcher.Matches(c.path, c.isDir)
				if got != c.want {
					t.Errorf("Matches(%q, isDir=%v) = %v, want %v", c.path, c.isDir, got, c.want)
				}
			}
		})
	}
}

func TestIgnoreMatcherNil(t *testing.T) {
	var matcher *ignoreMatcher
	if matcher.Matches("any.yaml", false) {
		t.Error("expected nil matcher to not match any path")
	}
}

func writeTestNodeYAML(t *testing.T, dir, filename, nodeID string) {
	t.Helper()
	content := "nodes:\n  - id: " + nodeID + "\n    type: Application\nlinks:\n"
	if err := os.WriteFile(filepath.Join(dir, filename), []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", filename, err)
	}
}

func nodeIDs(cfg *Config) []string {
	ids := make([]string, 0, len(cfg.Nodes))
	for _, n := range cfg.Nodes {
		ids = append(ids, n.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestLoadFolderWithYamltectureignore(t *testing.T) {
	t.Run("wildcards negation comments anchored and directory-only rules", func(t *testing.T) {
		dir := t.TempDir()

		writeTestNodeYAML(t, dir, "app.yaml", "app")
		writeTestNodeYAML(t, dir, "ignored.yaml", "ignored")
		writeTestNodeYAML(t, dir, "temp-1.yaml", "temp1")
		writeTestNodeYAML(t, dir, "temp-keep.yaml", "temp_keep")
		writeTestNodeYAML(t, dir, "root.yaml", "root")
		writeTestNodeYAML(t, dir, "nested-name.yaml", "nested_name")
		writeTestNodeYAML(t, dir, "file-not-dir.yaml", "file_not_dir")
		writeTestNodeYAML(t, dir, "deep.yaml", "deep")

		// Invalid YAML that is ignored must not break LoadFolder
		if err := os.WriteFile(filepath.Join(dir, "broken.draft.yaml"), []byte(":::not valid yaml::: ["), 0o644); err != nil {
			t.Fatalf("failed to write invalid ignored yaml: %v", err)
		}

		ignoreContent := strings.Join([]string{
			"# Comment line",
			"",
			"ignored.yaml",
			"temp-*.yaml",
			"!temp-keep.yaml",
			"*.draft.yaml",
			"/root.yaml",
			"sub/nested-name.yaml",
			"file-not-dir.yaml/",
			"**/deep.yaml",
		}, "\n") + "\n"

		if err := os.WriteFile(filepath.Join(dir, ".yamltectureignore"), []byte(ignoreContent), 0o644); err != nil {
			t.Fatalf("failed to write .yamltectureignore: %v", err)
		}

		cfg, err := LoadFolder(dir)
		if err != nil {
			t.Fatalf("LoadFolder returned unexpected error: %v", err)
		}

		got := nodeIDs(cfg)
		want := []string{"app", "file_not_dir", "nested_name", "temp_keep"}
		if !slices.Equal(got, want) {
			t.Errorf("loaded nodes = %v, want %v", got, want)
		}
	})

	t.Run("no ignore file loads all yaml files", func(t *testing.T) {
		dir := t.TempDir()
		writeTestNodeYAML(t, dir, "a.yaml", "a")
		writeTestNodeYAML(t, dir, "b.yaml", "b")

		cfg, err := LoadFolder(dir)
		if err != nil {
			t.Fatalf("LoadFolder returned unexpected error: %v", err)
		}

		got := nodeIDs(cfg)
		want := []string{"a", "b"}
		if !slices.Equal(got, want) {
			t.Errorf("loaded nodes = %v, want %v", got, want)
		}
	})

	t.Run("empty ignore file loads all yaml files", func(t *testing.T) {
		dir := t.TempDir()
		writeTestNodeYAML(t, dir, "a.yaml", "a")
		if err := os.WriteFile(filepath.Join(dir, ".yamltectureignore"), []byte(""), 0o644); err != nil {
			t.Fatalf("failed to write empty .yamltectureignore: %v", err)
		}

		cfg, err := LoadFolder(dir)
		if err != nil {
			t.Fatalf("LoadFolder returned unexpected error: %v", err)
		}

		got := nodeIDs(cfg)
		want := []string{"a"}
		if !slices.Equal(got, want) {
			t.Errorf("loaded nodes = %v, want %v", got, want)
		}
	})

	t.Run("all yaml files ignored returns empty config", func(t *testing.T) {
		dir := t.TempDir()
		writeTestNodeYAML(t, dir, "a.yaml", "a")
		if err := os.WriteFile(filepath.Join(dir, ".yamltectureignore"), []byte("*.yaml\n"), 0o644); err != nil {
			t.Fatalf("failed to write .yamltectureignore: %v", err)
		}

		cfg, err := LoadFolder(dir)
		if err != nil {
			t.Fatalf("LoadFolder returned unexpected error: %v", err)
		}
		if len(cfg.Nodes) != 0 || len(cfg.Links) != 0 {
			t.Errorf("expected empty config, got %d nodes and %d links", len(cfg.Nodes), len(cfg.Links))
		}
	})

	t.Run("yamltectureignore as directory returns error", func(t *testing.T) {
		dir := t.TempDir()
		writeTestNodeYAML(t, dir, "a.yaml", "a")
		if err := os.Mkdir(filepath.Join(dir, ".yamltectureignore"), 0o755); err != nil {
			t.Fatalf("failed to create .yamltectureignore directory: %v", err)
		}

		_, err := LoadFolder(dir)
		if err == nil {
			t.Fatal("expected error when .yamltectureignore is a directory, got nil")
		}
		if !strings.Contains(err.Error(), ".yamltectureignore") {
			t.Errorf("expected error mentioning .yamltectureignore, got: %v", err)
		}
	})

	t.Run("unreadable yamltectureignore returns error", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permission test not applicable on Windows or as root")
		}

		dir := t.TempDir()
		writeTestNodeYAML(t, dir, "a.yaml", "a")
		ignorePath := filepath.Join(dir, ".yamltectureignore")
		if err := os.WriteFile(ignorePath, []byte("a.yaml\n"), 0o000); err != nil {
			t.Fatalf("failed to write unreadable .yamltectureignore: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(ignorePath, 0o644)
		})

		_, err := LoadFolder(dir)
		if err == nil {
			t.Fatal("expected error when .yamltectureignore is unreadable, got nil")
		}
		if !strings.Contains(err.Error(), ".yamltectureignore") {
			t.Errorf("expected error mentioning .yamltectureignore, got: %v", err)
		}
	})
}
