// Package fs provides sandboxed filesystem operations restricted to an allowlist of paths.
package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Sandbox enforces path allowlisting for all filesystem operations.
// Any path outside the configured allowed prefixes is rejected.
type Sandbox struct {
	allowedPrefixes []string
}

// NewSandbox creates a new Sandbox with the given allowed path prefixes.
// If prefixes is empty or contains only "/", all paths are allowed (unsafe).
func NewSandbox(allowedPrefixes []string) (*Sandbox, error) {
	cleaned := make([]string, 0, len(allowedPrefixes))
	for _, p := range allowedPrefixes {
		cleaned = append(cleaned, filepath.Clean(p))
	}
	// Deduplicate.
	seen := make(map[string]bool)
	unique := make([]string, 0, len(cleaned))
	for _, p := range cleaned {
		if !seen[p] {
			seen[p] = true
			unique = append(unique, p)
		}
	}
	return &Sandbox{allowedPrefixes: unique}, nil
}

// AllowedPrefixes returns a copy of the allowed path prefixes.
func (s *Sandbox) AllowedPrefixes() []string {
	out := make([]string, len(s.allowedPrefixes))
	copy(out, s.allowedPrefixes)
	return out
}

// resolveAndCheck resolves a path relative to the sandbox root and validates
// it falls within one of the allowed prefixes.
func (s *Sandbox) resolveAndCheck(requestedPath string) (string, error) {
	abs, err := filepath.Abs(requestedPath)
	if err != nil {
		return "", fmt.Errorf("resolving path: %w", err)
	}
	abs = filepath.Clean(abs)

	// If "/" is allowed, everything passes.
	for _, prefix := range s.allowedPrefixes {
		if prefix == "/" {
			return abs, nil
		}
	}

	// Check if abs starts with any allowed prefix.
	allowed := false
	for _, prefix := range s.allowedPrefixes {
		// Ensure prefix is absolute.
		prefixAbs, err := filepath.Abs(prefix)
		if err != nil {
			continue
		}
		prefixAbs = filepath.Clean(prefixAbs)
		// Check exact match or subdirectory.
		if abs == prefixAbs || strings.HasPrefix(abs, prefixAbs+string(filepath.Separator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("path %s is not in the allowed paths list", abs)
	}
	return abs, nil
}

// Entry represents a single filesystem entry in directory listings.
type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
}

// ListDir returns the contents of a directory within an allowed path.
func (s *Sandbox) ListDir(requestedPath string) ([]Entry, error) {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("reading directory %s: %w", abs, err)
	}
	result := make([]Entry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		result = append(result, Entry{
			Name:    e.Name(),
			Path:    filepath.Join(abs, e.Name()),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return result, nil
}

// ReadFile reads and returns the contents of a file within an allowed path.
func (s *Sandbox) ReadFile(requestedPath string) (string, error) {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Clean(abs))
	if err != nil {
		return "", fmt.Errorf("reading file %s: %w", abs, err)
	}
	return string(data), nil
}

// WriteFile writes data to a file within an allowed path, creating parent directories if needed.
func (s *Sandbox) WriteFile(requestedPath, content string) error {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return err
	}
	// Create parent directories if they don't exist.
	parent := filepath.Dir(abs)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("creating parent directories for %s: %w", abs, err)
	}
	if err := os.WriteFile(abs, []byte(content), 0644); err != nil {
		return fmt.Errorf("writing file %s: %w", abs, err)
	}
	return nil
}

// CreateFile creates an empty file within an allowed path.
func (s *Sandbox) CreateFile(requestedPath string) error {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Clean(abs))
	if err != nil {
		return fmt.Errorf("creating file %s: %w", abs, err)
	}
	return f.Close()
}

// CreateDir creates a directory (and any parents) within an allowed path.
func (s *Sandbox) CreateDir(requestedPath string) error {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", abs, err)
	}
	return nil
}

// Delete removes a file or empty directory within an allowed path.
func (s *Sandbox) Delete(requestedPath string) error {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(abs); err != nil {
		return fmt.Errorf("deleting %s: %w", abs, err)
	}
	return nil
}

// Rename renames a file or directory within allowed paths.
// Both source and destination must be within allowed paths.
func (s *Sandbox) Rename(oldPath, newPath string) error {
	absOld, err := s.resolveAndCheck(oldPath)
	if err != nil {
		return err
	}
	absNew, err := s.resolveAndCheck(newPath)
	if err != nil {
		return err
	}
	// Create parent directory for the new path.
	parent := filepath.Dir(absNew)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("creating parent directories for %s: %w", absNew, err)
	}
	if err := os.Rename(absOld, absNew); err != nil {
		return fmt.Errorf("renaming %s to %s: %w", absOld, absNew, err)
	}
	return nil
}

// Exists checks if a path exists within an allowed path.
func (s *Sandbox) Exists(requestedPath string) (bool, error) {
	abs, err := s.resolveAndCheck(requestedPath)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("checking %s: %w", abs, err)
	}
	return true, nil
}
