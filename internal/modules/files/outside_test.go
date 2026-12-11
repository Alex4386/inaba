package files

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/db"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
)

func TestOutsideIsSavedInModuleSettings(t *testing.T) {
	g, err := db.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := g.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	// The modules package makes the table before any module starts.
	if err := g.AutoMigrate(&setting{}); err != nil {
		t.Fatal(err)
	}
	if on, err := loadOutside(g); err != nil || on {
		t.Fatalf("a fresh host: %v %v", on, err)
	}
	s := &service{db: g}
	if _, err := s.SaveFilesSettings(context.Background(), &inabav1.FilesSettings{Outside: true}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("saved without host-settings: %v", err)
	}
	if _, err := s.GetFilesSettings(context.Background(), &inabav1.GetFilesSettingsRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("read without host-settings: %v", err)
	}
	ctx := rpc.Trusted(context.Background())
	if set, err := s.SaveFilesSettings(ctx, &inabav1.FilesSettings{Outside: true}); err != nil || !set.Outside || !s.outside.Load() {
		t.Fatalf("saving on: %v %v", set, err)
	}
	if on, err := loadOutside(g); err != nil || !on {
		t.Fatalf("read back: %v %v", on, err)
	}
	if set, _ := s.GetFilesSettings(ctx, &inabav1.GetFilesSettingsRequest{}); !set.Outside {
		t.Fatalf("get: %v", set)
	}
	s.SaveFilesSettings(ctx, &inabav1.FilesSettings{})
	if on, _ := loadOutside(g); on {
		t.Fatal("saved off, read back on")
	}
}

// outsideThread is a thread whose folder holds a link to a file in another folder, and a picture.
func outsideThread(t *testing.T) (s *service, threadID, dir, outside string) {
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	s = &service{threads: h}
	dir, outside = t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644)
	os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(outside, "box"), 0o755)
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "link"))
	th, err := h.CreateThread(rpc.Trusted(context.Background()), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	return s, th.Id, dir, outside
}

func TestViewingOutsideTheFolder(t *testing.T) {
	s, id, dir, outside := outsideThread(t)
	ctx := rpc.Trusted(context.Background())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.WriteFile(filepath.Join(home, "notes.txt"), []byte("x"), 0o644)
	full := filepath.Join(outside, "secret")
	paths := []string{full, "link", "../" + filepath.Base(outside) + "/secret", "~/notes.txt"}

	// Off: as it always was.
	for _, path := range paths {
		if _, err := s.ReadFile(ctx, &inabav1.ReadFileRequest{ThreadId: id, Path: path}); err == nil {
			t.Errorf("off, read %s", path)
		}
	}
	if _, err := s.ListFolder(ctx, &inabav1.ListFolderRequest{ThreadId: id, Path: outside}); err == nil {
		t.Error("off, listed a folder outside")
	}

	s.outside.Store(true)
	for _, path := range paths {
		if f, err := s.ReadFile(ctx, &inabav1.ReadFileRequest{ThreadId: id, Path: path}); err != nil || string(f.Data) != "x" || !f.Outside {
			t.Errorf("on, reading %s: %v %v", path, f, err)
		}
	}
	if l, err := s.ListFolder(ctx, &inabav1.ListFolderRequest{ThreadId: id, Path: outside}); err != nil || len(l.Entries) != 2 || l.Entries[0].Name != "box" {
		t.Errorf("on, listing a folder outside: %v %v", l, err)
	}
	if f, err := s.ReadFile(ctx, &inabav1.ReadFileRequest{ThreadId: id, Path: "a.go"}); err != nil || string(f.Data) != "package a\n" || f.Outside {
		t.Errorf("on, reading inside: %v %v", f, err)
	}
	// A share on another machine is never looked at.
	if _, err := s.ReadFile(ctx, &inabav1.ReadFileRequest{ThreadId: id, Path: `\\server\share\x`}); err == nil {
		t.Error("read a share")
	}

	// Writing stays inside the folder, on or not.
	up := "../" + filepath.Base(outside)
	for _, path := range []string{full, "link", up + "/secret", "~/notes.txt"} {
		if _, err := s.WriteFile(ctx, &inabav1.WriteFileRequest{ThreadId: id, Path: path, Data: []byte("changed")}); err == nil {
			t.Errorf("on, saved %s", path)
		}
	}
	if _, err := s.CreateFile(ctx, &inabav1.CreateFileRequest{ThreadId: id, Path: up + "/made"}); err == nil {
		t.Error("on, made a file outside")
	}
	if _, err := s.DeleteFile(ctx, &inabav1.DeleteFileRequest{ThreadId: id, Path: up + "/secret"}); err == nil {
		t.Error("on, deleted a file outside")
	}
	if _, err := s.RenameFile(ctx, &inabav1.RenameFileRequest{ThreadId: id, Path: "a.go", NewPath: up + "/a.go"}); err == nil {
		t.Error("on, moved a file outside")
	}
	if _, err := s.RenameFile(ctx, &inabav1.RenameFileRequest{ThreadId: id, Path: up + "/secret", NewPath: "taken"}); err == nil {
		t.Error("on, moved a file in from outside")
	}
	if b, _ := os.ReadFile(full); string(b) != "x" {
		t.Fatalf("the file outside changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(outside, "made")); err == nil {
		t.Fatal("a file was made outside")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.go")); err != nil {
		t.Fatal("a.go moved")
	}
}

func TestRawFilesOutsideWhileOn(t *testing.T) {
	s, id, _, outside := outsideThread(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/threads/{thread_id}/raw", s.serveRaw)
	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/v1/threads/"+id+"/raw?"+query, nil))
		return w
	}
	full := "inline=1&path=" + url.QueryEscape(filepath.Join(outside, "secret"))
	if w := get(full); w.Code != http.StatusForbidden {
		t.Fatalf("off, a file outside: %d", w.Code)
	}
	s.outside.Store(true)
	for _, query := range []string{full, "path=link"} {
		w := get(query)
		if w.Code != 200 || w.Body.String() != "x" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Content-Security-Policy") != "sandbox" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("on, %s: %d %v", query, w.Code, w.Header())
		}
	}
}
