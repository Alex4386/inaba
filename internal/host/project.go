package host

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"google.golang.org/protobuf/encoding/protojson"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/db"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Project is a folder on this host that threads are grouped under.
type Project struct {
	ID   string `gorm:"primaryKey"`
	Name string
	Cwd  string
	// Icon is a picture as a data: URL; Pinned puts the project first.
	Icon   string
	Pinned bool
	// Archived puts the project away, out of the sidebar until archived ones are shown.
	Archived bool `gorm:"default:false"`
	// NewThread is the NewThreadDefaults message as JSON, in the column it always had.
	NewThread string `gorm:"column:new_thread"`
	// Tools is the ProjectTools message as JSON.
	Tools     string
	CreatedAt time.Time
}

func (p *Project) message() *inabav1.Project {
	m := &inabav1.Project{Id: p.ID, Name: p.Name, Cwd: p.Cwd, CreatedAt: timestamppb.New(p.CreatedAt), Icon: p.Icon, Pinned: p.Pinned, Archived: p.Archived}
	if p.NewThread != "" {
		d := &inabav1.NewThreadDefaults{}
		if protojson.Unmarshal([]byte(p.NewThread), d) == nil {
			m.NewThread = d
		}
	}
	if p.Tools != "" {
		tools := &inabav1.ProjectTools{}
		if protojson.Unmarshal([]byte(p.Tools), tools) == nil {
			m.Tools = tools
		}
	}
	return m
}

// Projects is the host's saved project list. The running host and the inaba CLI
// both work on the same file, so a change by one is seen by the other at once.
// Projects outlive the host process; the threads under them do not.
type Projects struct{ db *gorm.DB }

func OpenProjects(path string) (*Projects, error) {
	g, err := db.Open(path, &Project{})
	if err != nil {
		return nil, err
	}
	return &Projects{db: g}, nil
}

// Add saves a project for a folder, named after the folder unless a name is given.
func (p *Projects) Add(name, cwd string) (*Project, error) {
	if err := checkDir(cwd); err != nil {
		return nil, err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	project := &Project{ID: hex.EncodeToString(b), Name: name, Cwd: filepath.Clean(cwd)}
	if project.Name == "" {
		project.Name = filepath.Base(project.Cwd)
	}
	return project, p.db.Create(project).Error
}

func (p *Projects) List() ([]Project, error) {
	var projects []Project
	return projects, p.db.Order("pinned DESC, created_at").Find(&projects).Error
}

// Get returns the project, or nil when there is none with that id.
func (p *Projects) Get(id string) (*Project, error) {
	var projects []Project
	if err := p.db.Where("id = ?", id).Limit(1).Find(&projects).Error; err != nil || len(projects) == 0 {
		return nil, err
	}
	return &projects[0], nil
}

// Update saves changed columns of a project.
func (p *Projects) Update(id string, changes map[string]any) (bool, error) {
	res := p.db.Model(&Project{}).Where("id = ?", id).Updates(changes)
	return res.RowsAffected > 0, res.Error
}

// Delete reports whether there was a project to delete.
func (p *Projects) Delete(id string) (bool, error) {
	res := p.db.Where("id = ?", id).Delete(&Project{})
	return res.RowsAffected > 0, res.Error
}

// LoadProjects opens the project database the host keeps its projects in.
func (h *Host) LoadProjects(path string) error {
	projects, err := OpenProjects(path)
	h.projects = projects
	return err
}

var errNoProjects = connect.NewError(connect.CodeFailedPrecondition, "this host was started without a project database")

func (h *Host) CreateProject(ctx context.Context, req *inabav1.CreateProjectRequest) (*inabav1.Project, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	if h.projects == nil {
		return nil, errNoProjects
	}
	cwd := req.Cwd
	if req.GitInit && !req.Create {
		return nil, connect.NewError(connect.CodeInvalidArgument, "git init is for a new folder")
	}
	if req.Create {
		dir, err := h.newFolder(ctx, cwd, req.GitInit)
		if err != nil {
			return nil, err
		}
		cwd = dir
	}
	project, err := h.projects.Add(req.Name, cwd)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeInvalidArgument {
			return nil, err
		}
		return nil, connect.NewError(connect.CodeInternal, "could not save the project").WithCause(err)
	}
	return project.message(), nil
}

// newFolder makes path, a new folder in one that is there, for a project, and with gitInit a git repository of it.
func (h *Host) newFolder(ctx context.Context, path string, gitInit bool) (string, error) {
	if path = strings.TrimSpace(path); path == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, "say where the new folder goes")
	}
	dir := filepath.Clean(expandHome(path))
	name, parent := filepath.Base(dir), filepath.Dir(dir)
	if !filepath.IsAbs(dir) || !folderName(name) {
		return "", connect.NewError(connect.CodeInvalidArgument, "the new folder needs a name of its own, in a folder given in full")
	}
	if err := checkDir(parent); err != nil {
		return "", err
	}
	// Mkdir, not MkdirAll: one already there, made by someone else just now too, is refused, never taken over.
	if err := os.Mkdir(dir, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", connect.NewError(connect.CodeAlreadyExists, fmt.Sprintf("there is already a %s in that folder", name))
		}
		return "", connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if gitInit {
		if _, err := commandWithin(ctx, time.Minute, dir, nil, "git", "init", "-q"); err != nil {
			// Made just now, empty but for what git init left: the folder is this call's own to take back.
			_ = os.RemoveAll(dir)
			return "", connect.NewError(connect.CodeFailedPrecondition, err.Error())
		}
	}
	return dir, nil
}

// cloneTimeout bounds a clone: a large repository over a slow link takes a while.
const cloneTimeout = 30 * time.Minute

// cloneFolderKey is the setting of the folder clones go into.
const cloneFolderKey = "projects.clone-folder"

// cloneFolder is the folder clones go into, as set; the home folder until it is.
func (h *Host) cloneFolder() string {
	if f := h.setting(cloneFolderKey); f != "" {
		return f
	}
	return "~"
}

// cloneTarget is where a URL's clone goes in a folder, the one set for clones unless another is given; "" when
// the URL names no repository.
func (h *Host) cloneTarget(url, folder string) string {
	name := repoName(strings.TrimSpace(url))
	if !folderName(name) {
		return ""
	}
	if folder = strings.TrimSpace(folder); folder == "" {
		folder = h.cloneFolder()
	}
	return filepath.Join(folder, name)
}

// folderName is whether a name can be a new folder's, and a project's.
func folderName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && !rpc.LongName(name)
}

func (h *Host) GetCloneTarget(ctx context.Context, req *inabav1.GetCloneTargetRequest) (*inabav1.CloneTarget, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	return &inabav1.CloneTarget{Folder: h.cloneFolder(), Path: h.cloneTarget(req.Url, req.Folder)}, nil
}

func (h *Host) SetCloneFolder(ctx context.Context, req *inabav1.SetCloneFolderRequest) (*inabav1.CloneTarget, error) {
	if err := may(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	folder := strings.TrimSpace(req.Folder)
	if folder == "" {
		folder = "~"
	}
	if err := checkDir(expandHome(folder)); err != nil {
		return nil, err
	}
	if err := h.saveSetting(cloneFolderKey, folder); err != nil {
		return nil, err
	}
	return &inabav1.CloneTarget{Folder: folder}, nil
}

// CloneProject clones a repository into a new folder and adds it as a project.
func (h *Host) CloneProject(ctx context.Context, req *inabav1.CloneProjectRequest) (*inabav1.Project, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	if h.projects == nil {
		return nil, errNoProjects
	}
	url := strings.TrimSpace(req.Url)
	if url == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a repository to clone is needed")
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		if path = h.cloneTarget(url, ""); path == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "say which folder to clone into")
		}
	}
	dir := filepath.Clean(expandHome(path))
	name, parent := filepath.Base(dir), filepath.Dir(dir)
	if !folderName(name) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the new folder needs a name of its own")
	}
	if err := checkDir(parent); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Sprintf("there is already a %s in that folder", name))
	}
	// "--" so a URL that starts with "-" is not read as an option.
	if _, err := commandWithin(ctx, cloneTimeout, parent, nil, "git", "clone", "-q", "--", url, dir); err != nil {
		// The folder was not there before, so what a stopped clone left of it is the clone's own.
		_ = os.RemoveAll(dir)
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	project, err := h.projects.Add(name, dir)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "cloned, but could not save the project").WithCause(err)
	}
	return project.message(), nil
}

// repoName is the folder git clone would make for a URL: its last part, without ".git".
func repoName(url string) string {
	url = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(url, `/\`), ".git"), `/\`)
	if i := strings.LastIndexAny(url, `/\:`); i >= 0 {
		url = url[i+1:]
	}
	return url
}

// maxPicture bounds a project's picture; it travels with every project list.
const maxPicture = 128 << 10

func (h *Host) UpdateProject(ctx context.Context, req *inabav1.UpdateProjectRequest) (*inabav1.Project, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	if h.projects == nil {
		return nil, errNoProjects
	}
	changes := map[string]any{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || rpc.LongName(name) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("a name is 1 to %d characters", rpc.MaxName))
		}
		changes["name"] = name
	}
	if req.Icon != nil {
		if *req.Icon != "" {
			if _, _, err := rpc.Picture("a picture", *req.Icon, maxPicture, false); err != nil {
				return nil, err
			}
		}
		changes["icon"] = *req.Icon
	}
	if req.Pinned != nil {
		changes["pinned"] = *req.Pinned
	}
	if req.Archived != nil {
		changes["archived"] = *req.Archived
	}
	if req.NewThread != nil {
		b, err := protojson.Marshal(req.NewThread)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		changes["new_thread"] = string(b)
	}
	if req.Tools != nil {
		b, err := protojson.Marshal(req.Tools)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		changes["tools"] = string(b)
	}
	if len(changes) > 0 {
		found, err := h.projects.Update(req.ProjectId, changes)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, "could not save the change").WithCause(err)
		}
		if !found {
			return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
		}
	}
	p, err := h.projects.Get(req.ProjectId)
	if err != nil || p == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
	}
	return p.message(), nil
}

func (h *Host) ListProjects(context.Context, *inabav1.ListProjectsRequest) (*inabav1.ListProjectsResponse, error) {
	res := &inabav1.ListProjectsResponse{}
	if h.projects == nil {
		return res, nil
	}
	projects, err := h.projects.List()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read the projects").WithCause(err)
	}
	for i := range projects {
		res.Projects = append(res.Projects, projects[i].message())
	}
	return res, nil
}

// DeleteProject forgets the project. Its threads keep running; clients show a thread
// whose project is gone as one without a project.
func (h *Host) DeleteProject(ctx context.Context, req *inabav1.DeleteProjectRequest) (*inabav1.DeleteProjectResponse, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	if h.projects == nil {
		return nil, errNoProjects
	}
	found, err := h.projects.Delete(req.ProjectId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not save the change").WithCause(err)
	}
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
	}
	_ = h.dropSetting(autoResumeKey + ":p:" + req.ProjectId)
	_ = h.dropSetting(autoContinueKey + ":p:" + req.ProjectId)
	return &inabav1.DeleteProjectResponse{}, nil
}

// ListDirectory lets a caller who may add projects browse for the folder.
func (h *Host) ListDirectory(ctx context.Context, req *inabav1.ListDirectoryRequest) (*inabav1.ListDirectoryResponse, error) {
	if err := may(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	path := expandHome(req.Path)
	if err := checkDir(path); err != nil {
		return nil, err
	}
	path = filepath.Clean(path)
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "the host cannot read that folder")
	}
	res := &inabav1.ListDirectoryResponse{Path: path}
	if parent := filepath.Dir(path); parent != path {
		res.Parent = parent
	}
	for _, e := range entries {
		// Follow links, so a linked folder can be chosen like any other.
		info, err := os.Stat(filepath.Join(path, e.Name()))
		if err != nil || !info.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		_, gitErr := os.Stat(filepath.Join(path, e.Name(), ".git"))
		res.Entries = append(res.Entries, &inabav1.ListDirectoryResponse_Entry{Name: e.Name(), Git: gitErr == nil})
	}
	return res, nil
}

// expandHome reads "", "~" and "~/…" (or "~\\…" on Windows) against the host's home folder, as a shell would.
func expandHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == "" || path == "~" {
		return home
	}
	if len(path) > 1 && path[0] == '~' && os.IsPathSeparator(path[1]) {
		return filepath.Join(home, path[2:])
	}
	return path
}
