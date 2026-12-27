// Package files is the files module: finding, listing, reading, saving, making, renaming
// and deleting the files in a thread's folder.
package files

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/proc"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// Module is the files module, for a host to run.
var Module = module.Module{
	Name:        "files",
	Title:       "Files",
	Description: "Find files to point an agent at with @, and browse and read a thread's folder.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(func(threads module.Threads, store module.Store) (*service, error) {
			s := &service{threads: threads, db: store.DB}
			on, err := loadOutside(store.DB)
			s.outside.Store(on)
			return s, err
		}),
		module.Provide(func(s *service) module.Contribution {
			return module.Contribution{
				Services: func(server *connect.Server) { inabav1connect.RegisterFileServiceHandler(server, s) },
				// A file whole, at any size, for a browser to save or show: ReadFile's bytes stop at 1 MiB.
				Routes: map[string]http.Handler{
					"GET /v1/threads/{thread_id}/raw":   http.HandlerFunc(s.serveRaw),
					"GET /v1/projects/{project_id}/raw": http.HandlerFunc(s.serveRaw),
				},
			}
		}),
	),
}

const (
	maxSearchResults = 50
	// Past this many files a folder outside git is searched only in part.
	maxWalkedFiles = 20000
	// The most entries ListFolder sends of a folder, which outside the thread's folder may be /proc or a mount.
	maxFolderEntries = 5000
)

type service struct {
	inabav1connect.UnimplementedFileServiceHandler
	threads module.Threads
	db      *gorm.DB
	// FilesSettings.outside: files and folders outside a thread's folder may be viewed.
	outside atomic.Bool
}

// folderRef names a folder the way a files request does: by thread, or by project.
type folderRef interface {
	GetThreadId() string
	GetProjectId() string
}

// folder is the thread's folder when a thread is named, the project's otherwise.
func (s *service) folder(ref folderRef) (string, error) {
	ctx := rpc.Trusted(context.Background())
	if id := ref.GetProjectId(); id != "" && ref.GetThreadId() == "" {
		res, err := s.threads.ListProjects(ctx, &inabav1.ListProjectsRequest{})
		if err != nil {
			return "", err
		}
		for _, p := range res.Projects {
			if p.Id == id {
				return p.Cwd, nil
			}
		}
		return "", connect.NewError(connect.CodeNotFound, "no project "+id)
	}
	th, err := s.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: ref.GetThreadId()})
	if err != nil {
		return "", err
	}
	return th.Cwd, nil
}

// The most of a file ReadFile sends.
const maxReadBytes = 1 << 20

// inside resolves a path given relative to the thread's folder, refusing one that
// leads out of it, through .. or a symbolic link.
func (s *service) inside(ref folderRef, rel string) (string, error) {
	root, err := s.folder(ref)
	if err != nil {
		return "", err
	}
	if rel != "" && !filepath.IsLocal(rel) {
		return "", connect.NewError(connect.CodeInvalidArgument, rel+" is not a path inside the thread's folder")
	}
	path := filepath.Join(root, rel)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", connect.NewError(connect.CodeNotFound, rel+" does not exist in the thread's folder")
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	// Rel, not a prefix test, so a root of / or C:\ still holds its own files.
	if r, err := filepath.Rel(realRoot, real); err != nil || (r != "." && !filepath.IsLocal(r)) {
		return "", connect.NewError(connect.CodeInvalidArgument, rel+" leads outside the thread's folder")
	}
	return real, nil
}

// viewable resolves a path to read or list: inside the thread's folder, as inside does, or anywhere
// while FilesSettings.outside is on.
func (s *service) viewable(ref folderRef, path string) (real string, outside bool, err error) {
	if !s.outside.Load() {
		real, err = s.inside(ref, path)
		return real, false, err
	}
	return s.readable(ref, path)
}

func (s *service) ListFolder(_ context.Context, req *inabav1.ListFolderRequest) (*inabav1.ListFolderResponse, error) {
	dir, _, err := s.viewable(req, req.Path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot read that folder")
	}
	entries, err := f.ReadDir(maxFolderEntries)
	f.Close()
	if err != nil && err != io.EOF {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot read that folder")
	}
	res := &inabav1.ListFolderResponse{}
	for _, e := range entries {
		if e.Name() == ".git" {
			continue
		}
		// A name in another encoding is shown as far as it reads, as proto strings must be UTF-8.
		entry := &inabav1.ListFolderResponse_Entry{Name: proc.Text(e.Name())}
		// Follow links, so a linked folder opens like any other.
		if info, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
			entry.Folder, entry.Size = info.IsDir(), uint64(info.Size())
		}
		res.Entries = append(res.Entries, entry)
	}
	slices.SortFunc(res.Entries, func(a, b *inabav1.ListFolderResponse_Entry) int {
		if a.Folder != b.Folder {
			if a.Folder {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return res, nil
}

func (s *service) ReadFile(_ context.Context, req *inabav1.ReadFileRequest) (*inabav1.ReadFileResponse, error) {
	path, outside, err := s.viewable(req, req.Path)
	if err != nil {
		return nil, err
	}
	f, info, err := openFile(path, req.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxReadBytes))
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot read that file")
	}
	return &inabav1.ReadFileResponse{Data: data, MimeType: http.DetectContentType(data), Size: uint64(info.Size()), Truncated: info.Size() > maxReadBytes, Version: version(data), Outside: outside}, nil
}

// serveRaw sends a file of the thread's folder as it is, ?path= relative to the folder or in full.
// It is saved as a download, but for a picture asked for with ?inline=1, which a page may
// show; a picture so asked for may be anywhere the host's user reads, as in an agent's answer, and while
// FilesSettings.outside is on, any file may. Nothing it sends runs on inaba's origin: no sniffing, and a sandbox
// for the rest.
func (s *service) serveRaw(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	inline := r.URL.Query().Get("inline") == "1"
	ref := &inabav1.ReadFileRequest{ThreadId: r.PathValue("thread_id"), ProjectId: r.PathValue("project_id")}
	path, outside, err := s.readable(ref, rel)
	// Older answer links may have put a line suffix into the raw path. A literal filename takes precedence.
	if err != nil {
		if name, line := splitLineSuffix(rel); line > 0 {
			if real, external, resolveErr := s.readable(ref, name); resolveErr == nil {
				rel, path, outside, err = name, real, external, nil
			}
		}
	}
	if err != nil {
		http.Error(w, rpc.ErrorMessage(err), rpc.HTTPStatus(connect.CodeOf(err)))
		return
	}
	f, info, err := openFile(path, rel)
	if err != nil {
		http.Error(w, rpc.ErrorMessage(err), rpc.HTTPStatus(connect.CodeOf(err)))
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	kind := http.DetectContentType(head[:n])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "the host cannot read that file", http.StatusForbidden)
		return
	}
	// From outside the thread's folder only a picture goes, to be shown: what the agent's answer points at. One by
	// its name as well as its first bytes, which for some kinds are two letters any file may start with.
	if outside && !s.outside.Load() && !(inline && rasterImage(kind) && rasterName.MatchString(path)) {
		http.Error(w, rel+" is outside the thread's folder, and not a picture to show", http.StatusForbidden)
		return
	}
	disposition := "attachment"
	if inline && rasterImage(kind) {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filepath.Base(path)}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// readable resolves a path to read: one relative to the thread's folder, as inside does, or a full path, as an
// agent writes one in its answer. A full path may lead outside the folder, which outside says: the agent's
// scratch files, its screenshots in the temporary folder. While FilesSettings.outside is on, a relative path
// may lead out too, through .. or a symbolic link, and ~ is the host's user's home.
func (s *service) readable(ref folderRef, path string) (real string, outside bool, err error) {
	root, err := s.folder(ref)
	if err != nil {
		return "", false, err
	}
	name := path
	if !filepath.IsAbs(path) {
		if !s.outside.Load() {
			real, err = s.inside(ref, path)
			return real, false, err
		}
		if home, err := os.UserHomeDir(); err == nil && (path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~"+string(filepath.Separator))) {
			path = filepath.Join(home, path[1:])
		} else {
			path = filepath.Join(root, path)
		}
	}
	// Never a share on another machine (\\server\share on Windows): looking at one signs in to it, as the host's user.
	if v := filepath.VolumeName(path); len(v) >= 2 && os.IsPathSeparator(v[0]) && os.IsPathSeparator(v[1]) {
		return "", false, connect.NewError(connect.CodeInvalidArgument, name+" is not a file of this host")
	}
	if real, err = filepath.EvalSymlinks(path); err != nil {
		return "", false, connect.NewError(connect.CodeNotFound, name+" does not exist")
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	r, err := filepath.Rel(realRoot, real)
	return real, err != nil || (r != "." && !filepath.IsLocal(r)), nil
}

// openFile opens a regular file to read; anything else, a FIFO above all, could block the open forever.
func openFile(path, rel string) (*os.File, os.FileInfo, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot read that file")
	} else if info.IsDir() {
		return nil, nil, connect.NewError(connect.CodeInvalidArgument, rel+" is a folder")
	} else if !info.Mode().IsRegular() {
		return nil, nil, connect.NewError(connect.CodeInvalidArgument, rel+" is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot read that file")
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, connect.NewError(connect.CodeInvalidArgument, rel+" is not a regular file")
	}
	return f, info, nil
}

// rasterName matches the names of the pictures rasterImage tells by their bytes.
var rasterName = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|bmp|ico|avif)$`)

// rasterImage is whether a detected type is a picture a browser shows without running anything; SVG is not one.
func rasterImage(kind string) bool {
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/avif":
		return true
	}
	return false
}

// version names a file's content.
func version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

func (s *service) WriteFile(_ context.Context, req *inabav1.WriteFileRequest) (*inabav1.WriteFileResponse, error) {
	if len(req.Data) > maxReadBytes {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a file saved here is at most "+strconv.Itoa(maxReadBytes>>20)+" MiB")
	}
	path, err := s.inside(req, req.Path)
	if err != nil {
		return nil, err
	}
	if underGit(req.Path, path) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "files under .git are not saved from here")
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return nil, connect.NewError(connect.CodeInvalidArgument, req.Path+" is a folder")
		}
		mode = info.Mode().Perm()
		if req.BaseVersion != "" {
			if info.Size() > maxReadBytes {
				return nil, connect.NewError(connect.CodeFailedPrecondition, "the file is too large to save from here")
			}
			current, err := os.ReadFile(path)
			if err == nil && version(current) != req.BaseVersion {
				return nil, connect.NewError(connect.CodeAborted, req.Path+" changed since it was opened; reload it before saving")
			}
		}
	}
	// Written beside it and moved over, so a reader never sees half a file.
	// CreateTemp makes a new file, so a link planted at the name cannot send the write elsewhere.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".inaba-save-*")
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot write there")
	}
	_, err = tmp.Write(req.Data)
	err = errors.Join(err, tmp.Chmod(mode), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot write there")
	}
	return &inabav1.WriteFileResponse{Version: version(req.Data)}, nil
}

// underGit is whether a path, as given or as resolved, is in git's own files, which stay
// git's. The resolved path is checked too: where case does not matter, or through a link,
// .git has other names.
func underGit(rel, real string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(rel)+"/"+filepath.ToSlash(real), "/"), func(p string) bool { return strings.EqualFold(p, ".git") })
}

func (s *service) CreateFile(_ context.Context, req *inabav1.CreateFileRequest) (*inabav1.CreateFileResponse, error) {
	if req.Path == "" || !filepath.IsLocal(req.Path) {
		return nil, connect.NewError(connect.CodeInvalidArgument, req.Path+" is not a path inside the thread's folder")
	}
	// The deepest part of the path already there, resolved inside the folder; what is
	// missing below it is made step by step, so nothing it makes goes through a link.
	at, missing := filepath.Clean(req.Path), []string{}
	var base string
	for {
		real, err := s.inside(req, at)
		if err == nil {
			base = real
			break
		}
		if connect.CodeOf(err) != connect.CodeNotFound || at == "" {
			return nil, err
		}
		missing = append([]string{filepath.Base(at)}, missing...)
		if at = filepath.Dir(at); at == "." {
			at = ""
		}
	}
	if len(missing) == 0 {
		return nil, connect.NewError(connect.CodeAlreadyExists, req.Path+" already exists")
	}
	if underGit(req.Path, base) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "files under .git are not made from here")
	}
	path := base
	for i, name := range missing {
		path = filepath.Join(path, name)
		var err error
		if i < len(missing)-1 || req.Folder {
			err = os.Mkdir(path, 0o755)
		} else {
			var f *os.File
			// O_EXCL: never an existing file, nor a link planted at the name.
			if f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
				err = f.Close()
			}
		}
		if errors.Is(err, fs.ErrExist) {
			return nil, connect.NewError(connect.CodeAlreadyExists, req.Path+" already exists")
		} else if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot write there")
		}
	}
	return &inabav1.CreateFileResponse{}, nil
}

// entry is a file or folder in the thread's folder to delete or move, resolved as inside
// resolves it but for its own name, which is taken as it is: a link there is the link,
// never what it points at. Never the thread's folder itself, nor anything under .git.
func (s *service) entry(ref folderRef, rel string) (string, error) {
	if rel == "" || !filepath.IsLocal(rel) {
		return "", connect.NewError(connect.CodeInvalidArgument, rel+" is not a path inside the thread's folder")
	}
	rel = filepath.Clean(rel)
	if rel == "." {
		return "", connect.NewError(connect.CodeInvalidArgument, "not the thread's folder itself")
	}
	dir := filepath.Dir(rel)
	if dir == "." {
		dir = ""
	}
	parent, err := s.inside(ref, dir)
	if err != nil {
		return "", err
	}
	path := filepath.Join(parent, filepath.Base(rel))
	if underGit(rel, path) || isGit(parent, filepath.Base(rel)) {
		return "", connect.NewError(connect.CodeInvalidArgument, "files under .git are not changed from here")
	}
	return path, nil
}

// isGit is whether name in folder is .git by another name: Windows drops a trailing dot or
// space, so .git. is .git there, and takes a short name such as GIT~1 for it.
func isGit(folder, name string) bool {
	if strings.EqualFold(strings.TrimRight(name, ". "), ".git") {
		return true
	}
	git, err := os.Lstat(filepath.Join(folder, ".git"))
	if err != nil {
		return false
	}
	it, err := os.Lstat(filepath.Join(folder, name))
	return err == nil && os.SameFile(git, it)
}

func (s *service) DeleteFile(_ context.Context, req *inabav1.DeleteFileRequest) (*inabav1.DeleteFileResponse, error) {
	path, err := s.entry(req, req.Path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, req.Path+" does not exist in the thread's folder")
	}
	// RemoveAll removes a link itself, and never goes through links inside a folder.
	if err := os.RemoveAll(path); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot delete all of "+req.Path)
	}
	return &inabav1.DeleteFileResponse{}, nil
}

func (s *service) RenameFile(_ context.Context, req *inabav1.RenameFileRequest) (*inabav1.RenameFileResponse, error) {
	from, err := s.entry(req, req.Path)
	if err != nil {
		return nil, err
	}
	to, err := s.entry(req, req.NewPath)
	if err != nil {
		return nil, err
	}
	src, err := os.Lstat(from)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, req.Path+" does not exist in the thread's folder")
	}
	// Where case does not matter, a.txt to A.txt finds itself at the new path: that is a
	// rename of the one file, not a clash.
	if dst, e := os.Lstat(to); e == nil && strings.EqualFold(from, to) && os.SameFile(src, dst) {
		err = os.Rename(from, to)
	} else {
		err = renameNoReplace(from, to)
	}
	if errors.Is(err, fs.ErrExist) {
		return nil, connect.NewError(connect.CodeAlreadyExists, req.NewPath+" already exists")
	} else if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the host cannot move "+req.Path+" there")
	}
	return &inabav1.RenameFileResponse{}, nil
}

// renameChecked is renameNoReplace where the system or file system has no rename that refuses
// to replace: Windows, and on macOS or Linux a file system without one, such as a network share.
// shortcut: something made at to between the check and the rename is replaced; MoveFileEx without
// MOVEFILE_REPLACE_EXISTING on Windows, or os.Link then os.Remove for a file elsewhere, would close
// that, if it comes to matter.
func renameChecked(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return fs.ErrExist
	}
	return os.Rename(from, to)
}

func (s *service) SearchFiles(ctx context.Context, req *inabav1.SearchFilesRequest) (*inabav1.SearchFilesResponse, error) {
	dir, err := s.folder(req)
	if err != nil {
		return nil, err
	}
	var paths []string
	if out, err := gitFiles(ctx, dir); err == nil {
		paths = strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	} else {
		// Not a repository: walk it, skipping hidden folders and dependencies.
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || len(paths) >= maxWalkedFiles {
				return filepath.SkipDir
			}
			if d.IsDir() && path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, path)
				paths = append(paths, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	found := matchPaths(paths, req.Query, maxSearchResults)
	for i, p := range found {
		found[i] = proc.Text(p)
	}
	return &inabav1.SearchFilesResponse{Paths: found}, nil
}

// matchPaths keeps the paths holding the query's letters in order, case aside, best
// first: the query inside the file name, then inside the path, then scattered; shorter
// paths first within each.
func matchPaths(paths []string, query string, limit int) []string {
	q := strings.ToLower(query)
	type match struct {
		path string
		rank int
	}
	var found []match
	for _, p := range paths {
		if p == "" {
			continue
		}
		lower := strings.ToLower(p)
		rank := 2
		switch {
		case strings.Contains(strings.ToLower(filepath.Base(p)), q):
			rank = 0
		case strings.Contains(lower, q):
			rank = 1
		case !inOrder(lower, q):
			continue
		}
		found = append(found, match{p, rank})
	}
	slices.SortStableFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(len(a.path), len(b.path)), strings.Compare(a.path, b.path))
	})
	out := make([]string, 0, min(limit, len(found)))
	for _, m := range found[:min(limit, len(found))] {
		out = append(out, m.path)
	}
	return out
}

func inOrder(s, letters string) bool {
	for _, r := range letters {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+len(string(r)):]
	}
	return true
}

// gitFiles lists the files git sees in dir, tracked and untracked, ignored ones left out.
func gitFiles(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return string(out), err
}

const (
	maxGrepMatches = 500
	maxGrepPerFile = 50
	// A file larger than this is left out of a search outside git.
	maxGrepFileBytes = 1 << 20
	// Lines longer than this in git grep's output end the search there.
	maxGrepLineBytes = 1 << 20
	// How much of a matching line is sent, in bytes, around the match.
	grepContext = 200
	grepTimeout = 10 * time.Second
)

func (s *service) GrepFiles(ctx context.Context, req *inabav1.GrepFilesRequest) (*inabav1.GrepFilesResponse, error) {
	dir, err := s.folder(req)
	if err != nil {
		return nil, err
	}
	res := &inabav1.GrepFilesResponse{}
	if req.Query == "" {
		return res, nil
	}
	// The same pattern finds where in a line the match is, whichever way the lines were found.
	expr := req.Query
	if !req.Regex {
		expr = regexp.QuoteMeta(expr)
	}
	// Group 1 is the match; whole words are edged by hand, as \b only knows ASCII letters.
	expr = "(" + expr + ")"
	if req.WholeWord {
		expr = `(?:^|[^\p{L}\p{N}_])` + expr + `(?:[^\p{L}\p{N}_]|$)`
	}
	if !req.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "not a regular expression: "+err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, grepTimeout)
	defer cancel()
	g := &grep{re: re, res: res}
	if err := g.git(ctx, dir, req); err != nil {
		if bad := (*badPattern)(nil); errors.As(err, &bad) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "not a regular expression: "+bad.msg)
		}
		if ctx.Err() == nil && !g.full() {
			// Not a repository, or git cannot search it: read the files here.
			g.res.Matches, g.res.Truncated, g.counts = nil, false, nil
			g.walk(ctx, dir)
		}
	}
	if ctx.Err() != nil {
		res.Truncated = true
	}
	return res, nil
}

type grep struct {
	re     *regexp.Regexp
	res    *inabav1.GrepFilesResponse
	counts map[string]int
}

// badPattern is git refusing the query, which Go's syntax accepted.
type badPattern struct{ msg string }

func (e *badPattern) Error() string { return e.msg }

func (g *grep) full() bool { return len(g.res.Matches) >= maxGrepMatches }

// add records a match of path's line n, unless the file or the search has had its share.
func (g *grep) add(path string, n int, line string) {
	// Lines in another encoding are read as proc.Text reads them, as proto strings must be UTF-8.
	path, line = proc.Text(path), proc.Text(line)
	if g.counts == nil {
		g.counts = map[string]int{}
	}
	if g.full() || g.counts[path] >= maxGrepPerFile {
		g.res.Truncated = true
		return
	}
	loc := g.re.FindStringSubmatchIndex(line)
	if loc == nil {
		return
	}
	g.counts[path]++
	from, to := loc[2], loc[3]
	col := utf16Len(line[:from]) + 1
	// Around the match, cut on whole characters, without leading space; a long match is cut too.
	start, end := max(0, from-grepContext/4), min(len(line), from+grepContext*3/4)
	for start > 0 && !utf8.RuneStart(line[start]) {
		start--
	}
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end++
	}
	text := strings.TrimLeft(line[start:end], " \t")
	start = end - len(text)
	if start > from {
		start = from
		text = line[start:end]
	}
	ms := utf16Len(line[start:from])
	g.res.Matches = append(g.res.Matches, &inabav1.GrepFilesResponse_Match{
		Path: path, Line: uint32(n), Column: uint32(col), Text: text,
		MatchStart: uint32(ms), MatchEnd: uint32(ms + utf16Len(line[from:min(to, end)])),
	})
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// git searches with git grep, which leaves ignored and binary files out.
func (g *grep) git(ctx context.Context, dir string, req *inabav1.GrepFilesRequest) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	// shortcut: git's -E is POSIX, so Go-only syntax such as \d matches nothing here; -P if that is missed.
	args := []string{"grep", "-n", "-z", "-I", "--no-color", "--no-column", "--no-full-name", "--untracked", "-E"}
	if !req.Regex {
		args[len(args)-1] = "-F"
	}
	if !req.CaseSensitive {
		args = append(args, "-i")
	}
	if req.WholeWord {
		args = append(args, "-w")
	}
	// -e, so a query starting with - is not taken for an option.
	cmd := exec.CommandContext(ctx, "git", append(args, "-e", req.Query)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, maxGrepLineBytes)
	for sc.Scan() {
		if g.full() {
			break
		}
		// path NUL line NUL text
		parts := strings.SplitN(sc.Text(), "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		n, _ := strconv.Atoi(parts[1])
		g.add(parts[0], n, strings.TrimSuffix(parts[2], "\r"))
	}
	if sc.Err() != nil || g.full() {
		g.res.Truncated = true
		stop()
		_ = cmd.Wait()
		return nil
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil // nothing matched
	}
	// git's POSIX syntax refuses some of Go's, such as (?:x); outside git it would search ignored files.
	// Its wording differs (Apple's git never says "regular expression"), and exit 128 is also "not a
	// repository", so a 128 in a work tree is taken for the pattern.
	if msg := stderr.String(); req.Regex && (strings.Contains(msg, "regular expression") || errors.As(err, &exit) && exit.ExitCode() == 128 && inWorkTree(ctx, dir)) {
		return &badPattern{strings.TrimSpace(strings.TrimPrefix(msg, "fatal: "))}
	}
	return err
}

func inWorkTree(ctx context.Context, dir string) bool {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = dir
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// walk searches the folder outside git, skipping hidden folders, dependencies, links,
// binary files and large ones.
func (g *grep) walk(ctx context.Context, dir string) {
	files := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || g.full() || files >= maxWalkedFiles {
			// shortcut: says truncated once full even if nothing more would match.
			g.res.Truncated = true
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		files++
		if info, err := d.Info(); err != nil || info.Size() > maxGrepFileBytes {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		for i, line := range strings.Split(string(data), "\n") {
			if g.re.MatchString(line) {
				g.add(rel, i+1, strings.TrimSuffix(line, "\r"))
			}
		}
		return nil
	})
}
