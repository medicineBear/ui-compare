package comparison

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

var errLocation = errors.New("保存位置已变化或不可用，请重新选择目录并确认")
var errReport = errors.New("报告或所在目录已变化，请重新核对保存位置与任务")

// File.Stat obtains the ID from the open handle immediately. On Windows
// os.Stat can defer looking up the ID by path until the first SameFile call.
func rootInfo(root *os.Root) (os.FileInfo, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, errLocation
	}
	defer f.Close()
	return f.Stat()
}

func objectID(path string, directory bool) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
		return nil, errLocation
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errLocation
	}
	defer f.Close()
	return f.Stat()
}

// An output choice is shared only while the selected directory stays the
// same. Each preview and completed report retains its own choice. System
// ancestors such as macOS /var may be aliases. Pin their resolved target.
type OutputLocation struct {
	mu                     sync.Mutex
	path, anchor, resolved string
	info                   os.FileInfo
	config                 os.FileInfo
	missing                []string
	create                 bool
}

func SelectOutput(path string, create bool) (*OutputLocation, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errLocation
	}
	l := &OutputLocation{path: path, anchor: path, create: create}
	if create {
		// Only the app directory and Reports may need creation.
		for len(l.missing) < 2 {
			info, err := os.Lstat(l.anchor)
			if err == nil && info.IsDir() {
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				return nil, errLocation
			}
			l.missing = append(l.missing, filepath.Base(l.anchor))
			l.anchor = filepath.Dir(l.anchor)
		}
		slices.Reverse(l.missing)
		if len(l.missing) == 0 {
			config, err := objectID(filepath.Dir(path), true)
			if err != nil {
				return nil, errLocation
			}
			l.config = config
		}
	}
	if !l.validPath() {
		return nil, errLocation
	}
	var err error
	l.resolved, err = filepath.EvalSymlinks(l.anchor)
	if err != nil {
		return nil, errLocation
	}
	root, err := os.OpenRoot(l.anchor)
	if err != nil {
		return nil, errLocation
	}
	defer root.Close()
	l.info, err = rootInfo(root)
	if err != nil {
		return nil, errLocation
	}
	return l, nil
}

func (l *OutputLocation) validPath() bool {
	if l.create && len(l.missing) == 1 {
		if info, err := os.Lstat(l.anchor); err != nil || !info.IsDir() {
			return false
		}
	}
	if l.config != nil {
		if info, err := objectID(filepath.Dir(l.path), true); err != nil || !os.SameFile(l.config, info) {
			return false
		}
	}
	if len(l.missing) != 0 {
		_, err := os.Lstat(filepath.Join(l.anchor, l.missing[0]))
		return errors.Is(err, os.ErrNotExist)
	}
	info, err := os.Lstat(l.path)
	return err == nil && info.IsDir()
}

// Resolve and check the choice again immediately before using it. Create
// absent default components one at a time relative to the verified handle.
func (l *OutputLocation) open(path string, create bool) (*os.Root, error) {
	if l == nil || path != l.path {
		return nil, errLocation
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.validPath() {
		return nil, errLocation
	}
	real, err := filepath.EvalSymlinks(l.anchor)
	if err != nil || real != l.resolved {
		return nil, errLocation
	}
	root, err := os.OpenRoot(l.anchor)
	if err != nil {
		return nil, errLocation
	}
	if info, err := rootInfo(root); err != nil || !os.SameFile(info, l.info) {
		root.Close()
		return nil, errLocation
	}
	for create && len(l.missing) > 0 {
		name := l.missing[0]
		if err := root.Mkdir(name, 0700); err != nil {
			root.Close()
			if errors.Is(err, os.ErrExist) {
				return nil, errLocation
			}
			return nil, errWrite
		}
		child, err := root.OpenRoot(name)
		root.Close()
		if err != nil {
			return nil, errLocation
		}
		root = child
		info, err := rootInfo(root)
		if err != nil {
			root.Close()
			return nil, errLocation
		}
		if len(l.missing) == 1 {
			l.config = l.info
		}
		l.anchor = filepath.Join(l.anchor, name)
		l.resolved = filepath.Join(l.resolved, name)
		l.info = info
		l.missing = l.missing[1:]
		if !l.validPath() {
			root.Close()
			return nil, errLocation
		}
	}
	return root, nil
}

func (l *OutputLocation) Check(path string, create bool) error {
	root, err := l.open(path, create)
	if err != nil {
		return err
	}
	root.Close()
	return nil
}

func (f *RunFolder) Check(path string) error {
	if f == nil {
		return errLocation
	}
	if err := f.Validate(); err != nil {
		return err
	}
	if err := f.Location.Check(path, false); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(path, f.Name)); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return errors.New("同名文件或目录已存在，请更换目录名")
		}
		return errLocation
	}
	return nil
}

// A report is tied to the task and file actually generated, independently
// of subsequent changes to the workspace preference. Never serialize IDs.
type ReportIdentity struct {
	location   *OutputLocation
	dir        string
	task, file os.FileInfo
	digest     [sha256.Size]byte
}

func (r *ReportIdentity) checkDir() error {
	if r == nil || r.location.Check(filepath.Dir(r.dir), false) != nil {
		return errLocation
	}
	info, err := objectID(r.dir, true)
	if err != nil || !os.SameFile(info, r.task) {
		return errLocation
	}
	return nil
}

func (r *ReportIdentity) Check(path string) error {
	if r == nil || r.file == nil || path != filepath.Join(r.dir, "report.html") || r.checkDir() != nil {
		return errReport
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errReport
	}
	f, err := os.Open(path)
	if err != nil {
		return errReport
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !os.SameFile(info, r.file) || info.Size() != r.file.Size() {
		return errReport
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, r.file.Size()+1)); err != nil || !slices.Equal(h.Sum(nil), r.digest[:]) {
		return errReport
	}
	// Recheck the path after reading, immediately before the system opener.
	info, err = objectID(path, false)
	if err != nil || r.checkDir() != nil || !os.SameFile(info, r.file) {
		return errReport
	}
	return nil
}

type runOutput struct {
	dir      string
	root     *os.Root
	report   *ReportIdentity
	children map[string]os.FileInfo
}
type outputKey struct{}

// OutputRoot returns a caller-owned handle beneath this task's original
// directory, even if a parent is renamed after validation. Standalone helpers
// and unnamed CLI jobs keep their ordinary directory behavior.
func OutputRoot(ctx context.Context, dir string) (*os.Root, error) {
	out, _ := ctx.Value(outputKey{}).(*runOutput)
	if out == nil {
		return os.OpenRoot(dir)
	}
	if err := out.report.checkDir(); err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(out.report.dir, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errLocation
	}
	if info, err := out.root.Lstat(rel); err != nil || !info.IsDir() {
		return nil, errLocation
	}
	root, err := out.root.OpenRoot(rel)
	if err != nil {
		return nil, errLocation
	}
	if rel != "." {
		original := out.children[rel]
		if current, err := rootInfo(root); err != nil || original == nil || !os.SameFile(original, current) {
			root.Close()
			return nil, errLocation
		}
	}
	return root, nil
}
