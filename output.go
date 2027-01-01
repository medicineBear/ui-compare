package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ui-compare/internal/comparison"
)

const (
	outputFile    = "desktop-output.json"
	maxPreference = 256 << 10
)

var errFolder = errors.New("保存位置已不可用，请重新选择目录或恢复默认")

// One preference per desktop. Each task snapshots the displayed parent so
// changing workspaces cannot redirect an active task or a pending preview.
type reportFolders struct {
	mu                sync.Mutex
	root, defaultPath string
	path, warning     string
}

func validParent(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && utf8.ValidString(path) &&
		!strings.ContainsAny(path, "\x00\r\n")
}

func usableRoot(path string) bool {
	if !validParent(path) {
		return false
	}
	info, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist) || (err == nil && info.IsDir())
}

func readPreference(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxPreference {
		return nil, errFolder
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPreference+1))
	if err != nil || len(data) > maxPreference || !utf8.Valid(data) {
		return nil, errFolder
	}
	return data, nil
}

// Read only the string written by QSettings for reports/folder. Never write
// to desktop.ini or treat unknown Qt value encodings as paths.
func legacyFolder(data []byte) (string, error) {
	reports := false
	for line := range strings.SplitSeq(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			reports = line == "[reports]"
		}
		key, value, ok := strings.Cut(line, "=")
		if reports && ok && strings.TrimSpace(key) == "folder" {
			value = strings.TrimSpace(value)
			if !strings.HasPrefix(value, `"`) {
				value = `"` + value + `"`
			}
			return strconv.Unquote(value)
		}
	}
	return "", os.ErrNotExist
}

func newReportFolders(root string) *reportFolders {
	s := &reportFolders{}
	if !usableRoot(root) {
		s.warning = "无法定位本机默认位置，请选择保存目录。"
		return s
	}
	s.root = root
	s.defaultPath = filepath.Join(root, "Reports")
	s.path = s.defaultPath
	var path string
	data, err := readPreference(filepath.Join(root, outputFile))
	if errors.Is(err, os.ErrNotExist) {
		data, err = readPreference(filepath.Join(root, "desktop.ini"))
		if err == nil {
			path, err = legacyFolder(data)
		}
	} else if err == nil {
		err = json.Unmarshal(data, &path)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil || !validParent(path):
		s.warning = "无法读取保存位置，已回到默认目录，请核对。"
	default:
		s.path = path
	}
	return s
}

func (s *reportFolders) save(path string) bool {
	if !usableRoot(s.root) || os.MkdirAll(s.root, 0700) != nil {
		return false
	}
	file := filepath.Join(s.root, outputFile)
	if info, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) && (err != nil || !info.Mode().IsRegular()) {
		return false
	}
	f, err := os.CreateTemp(s.root, ".output-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(path)
	return f.Close() == nil && err == nil && os.Rename(f.Name(), file) == nil
}

func (o *offline) refreshOutput() {
	s := o.folders
	s.mu.Lock()
	defer s.mu.Unlock()
	o.state.Paths["output"], o.state.OutputWarning = s.path, s.warning
}

// Called only while idle, with the task lock held. A cancelled native dialog
// leaves both the last report and the persisted parent intact.
func (o *offline) reportAction(w http.ResponseWriter, action string) bool {
	var err error
	switch action {
	case "output":
		o.picking = true
		o.mu.Unlock()
		path, pickErr := o.pick("output")
		o.mu.Lock()
		o.picking = false
		if pickErr != nil || o.closing {
			http.Error(w, "无法打开目录选择窗口", http.StatusConflict)
			return false
		}
		if path != "" {
			err = o.setOutput(path)
		}
	case "default":
		err = o.setOutput(o.folders.defaultPath)
	case "folder":
		err = o.openFolder()
	case "open":
		err = o.openReport()
		if err == nil {
			o.state.OpenWarning = ""
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
	return err == nil
}

func (o *offline) setOutput(path string) error {
	s := o.folders
	if !validParent(path) || path == s.defaultPath && !usableRoot(s.root) {
		return errFolder
	}
	if path != s.defaultPath {
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return errFolder
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path, s.warning = path, ""
	if !s.save(path) {
		s.warning = "无法记住保存位置，本次选择仅在当前窗口生效。"
	}
	o.state.Paths["output"], o.state.OutputWarning = path, s.warning
	o.state.Result, o.state.Error, o.state.OpenWarning = nil, "", ""
	return nil
}

func (o *offline) openFolder() error {
	path := o.state.Paths["output"]
	if path == "" {
		return errFolder
	}
	if path == o.folders.defaultPath && (!usableRoot(o.folders.root) || os.MkdirAll(path, 0700) != nil) {
		return errFolder
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		return errFolder
	}
	if o.open(path) != nil {
		return errors.New("无法打开报告目录，请手动打开")
	}
	return nil
}

func autoName() string {
	var suffix [4]byte
	rand.Read(suffix[:])
	return fmt.Sprintf("%s-%x", time.Now().Format("20060102-150405"), suffix)
}

func (o *offline) runFolder(name string) (*comparison.RunFolder, error) {
	parent := o.state.Paths["output"]
	if !validParent(parent) || parent == o.folders.defaultPath && !usableRoot(o.folders.root) {
		return nil, errFolder
	}
	if strings.TrimSpace(name) == "" {
		name = autoName()
	}
	folder := &comparison.RunFolder{Name: name, CreateParent: parent == o.folders.defaultPath}
	if err := folder.Validate(); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(parent); err != nil || !info.IsDir() {
		if !folder.CreateParent || !errors.Is(err, os.ErrNotExist) {
			return nil, errFolder
		}
	}
	if _, err := os.Lstat(filepath.Join(parent, name)); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return nil, errors.New("同名文件或目录已存在，请更换目录名")
		}
		return nil, errFolder
	}
	return folder, nil
}

func (o *offline) openReport() error {
	if o.state.Result == nil || o.state.Error != "" {
		return errors.New("没有可打开的报告")
	}
	path := o.state.Result.Report
	if info, err := os.Lstat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return errFolder
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return errors.New("报告已移除或为链接")
	}
	if o.open(path) != nil {
		return errors.New("请从保存目录手动打开报告")
	}
	return nil
}

func (o *offline) finishReport(result *comparison.Result) {
	o.state.Result = summarize(result)
	if o.autoOpen && !o.closing {
		if err := o.openReport(); err != nil {
			o.state.OpenWarning = err.Error()
		}
	}
}
