//go:build unix

package stub

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestAFailedStartStopsWhatItStarted(t *testing.T) {
	dir := t.TempDir()
	manifest, pid := filepath.Join(dir, "whisk.yaml"), filepath.Join(dir, "pid")
	if err := os.WriteFile(manifest, []byte("whisk: 1\nname: fixture\ndatabase: none\nmigrate: 'while [ ! -s "+pid+" ]; do sleep 0.05; done; exit 1'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Run(context.Background(), Options{ManifestPath: manifest, Listen: "127.0.0.1:0", API: "127.0.0.1:0", Internal: "127.0.0.1:0",
		InngestPort: "1", InngestCmd: "echo $$ > " + pid + "; exec sleep 300 #", Migrate: true, Log: io.Discard}, []string{"true"})
	if err == nil || !strings.Contains(err.Error(), "MIGRATE_FAILED") {
		t.Fatalf("Run = %v, want the migration's failure", err)
	}
	written, err := os.ReadFile(pid)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := strconv.Atoi(strings.TrimSpace(string(written)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(engine, 0); err == nil {
		_ = syscall.Kill(engine, syscall.SIGKILL)
		t.Error("the workflow engine still runs after the start failed")
	}
}
