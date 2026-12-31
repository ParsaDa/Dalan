package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/files"
)

// A folder travels as one zip and a file in parts; both must arrive as they were.
func TestSendCopiesFilesAndFoldersWhole(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XUI_FILES_FOLDER", home)
	big := make([]byte, files.ChunkBytes+123)
	for i := range big {
		big[i] = byte(i * 7)
	}
	for name, body := range map[string][]byte{"big.bin": big, "docs/in/a.txt": []byte("a"), "docs/b.txt": []byte("b"), "to/docs/kept.txt": []byte("k")} {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &FileService{}
	host, _, err := s.On(SitePathDirect)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.Send(host, []string{home + "/big.bin", home + "/docs"}, host, home+"/to")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := awaitJob(context.Background(), host, job); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"to/big.bin": string(big), "to/docs (2)/in/a.txt": "a", "to/docs (2)/b.txt": "b", "to/docs/kept.txt": "k"} {
		if got, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(got) != want {
			t.Errorf("%s arrived with %d bytes, want %d (%v)", name, len(got), len(want), err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(home, ".dalan", "uploads")); len(left) != 0 {
		t.Errorf("the copy left %d files behind", len(left))
	}
}
