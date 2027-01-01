package project

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"svc/internal/apperr"
)

// Registry is the list of projects the GUI shows, stored as paths in
// <svcDir>/projects.json. It deliberately holds nothing else: the pins live in
// each project's own .svc.toml, so registering a project copies nothing and
// there is no second copy that could drift from the file in the repository.
//
// Every mutation re-reads the file first (write-before-reread) and replaces it
// atomically, so two writers -- a terminal and the window -- cannot clobber
// each other's entries.
type Registry struct {
	path string
}

// NewRegistry points a Registry at a SVC home's projects.json.
func NewRegistry(svcDir string) *Registry {
	return &Registry{path: filepath.Join(svcDir, RegistryFile)}
}

// Path is where this registry is stored.
func (r *Registry) Path() string { return r.path }

// registryDoc is the on-disk shape. A JSON object rather than a bare array so
// a later field can be added without breaking older readers.
type registryDoc struct {
	Projects []string `json:"projects"`
}

// List returns the registered project directories. A missing file is an empty
// list, not an error: a user who never registered a project has no file.
func (r *Registry) List() ([]string, error) {
	data, err := os.ReadFile(r.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var doc registryDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", r.path, err)
	}
	out := make([]string, 0, len(doc.Projects))
	for _, dir := range doc.Projects {
		if dir == "" {
			continue
		}
		out = append(out, filepath.Clean(dir))
	}
	return out, nil
}

// Add registers dir. Registering a directory that is already registered is a
// no-op, so calling it after every pin write costs nothing.
func (r *Registry) Add(dir string) error {
	dir = filepath.Clean(dir)
	list, err := r.List()
	if err != nil {
		return err
	}
	if slices.Contains(list, dir) {
		return nil
	}
	return r.save(append(list, dir))
}

// Remove unregisters dir. It does not touch anything inside the directory --
// the .svc.toml in the repository is the user's file, not ours to delete. A
// directory that is not registered is ProjectNotRegistered rather than a
// silent success, so a mistyped path is visible to the caller.
func (r *Registry) Remove(dir string) error {
	dir = filepath.Clean(dir)
	list, err := r.List()
	if err != nil {
		return err
	}
	if !slices.Contains(list, dir) {
		return apperr.New(apperr.ProjectNotRegistered, map[string]string{"path": dir})
	}
	kept := slices.DeleteFunc(list, func(p string) bool { return p == dir })
	return r.save(kept)
}

func (r *Registry) save(list []string) error {
	if list == nil {
		list = []string{}
	}
	data, err := json.MarshalIndent(registryDoc{Projects: list}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(r.path, append(data, '\n'))
}
