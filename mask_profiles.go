package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"ui-compare/internal/capture"
)

const (
	maskFile      = "mask-profiles.json"
	maskFileLimit = 2 << 20
)

var (
	errMaskRead      = errors.New("无法安全读取本机遮挡方案，请检查文件格式和权限。仍可临时应用规则。")
	errMaskWrite     = errors.New("无法保存本机遮挡方案，请检查目录权限和磁盘空间。")
	errMaskStale     = errors.New("方案已被其他窗口修改，请重新打开自定义遮挡。")
	errMaskName      = errors.New("方案名应为 1 至 64 个可显示字符。")
	errMaskFormat    = errors.New("遮挡方案格式无效。")
	errMaskDuplicate = errors.New("方案名已存在，请换一个名称。")
)

func maskDirectory() string {
	if runtime.GOOS == "windows" {
		if root, err := os.UserCacheDir(); err == nil && filepath.IsAbs(root) {
			return filepath.Join(root, "UICompare")
		}
	} else if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		return filepath.Join(home, ".ui-compare")
	}
	return ""
}

func validMaskName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= 64 && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// Duplicate names or unknown fields would be lost on the next save. Reject
// such files without writing anything, even if most profiles are readable.
func maskObject(data []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') || !utf8.Valid(data) {
		return nil, errMaskFormat
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		var raw json.RawMessage
		if err != nil || !ok || out[name] != nil || dec.Decode(&raw) != nil {
			return nil, errMaskFormat
		}
		out[name] = raw
	}
	if _, err := dec.Token(); err != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errMaskFormat
	}
	return out, nil
}

// class:/tag: element rules stay in the existing valueMasks.rules string list.
// defaultMasks is optional so older saved files keep loading with it disabled.
func maskProfile(raw []byte) (capture.MaskOptions, error) {
	var options capture.MaskOptions
	fields, err := maskObject(raw)
	if err != nil {
		return options, errMaskFormat
	}
	for key := range fields {
		switch key {
		case "ignoreTime", "defaultMasks", "valueMasks":
		default:
			return options, errMaskFormat
		}
	}
	ignoreTime, ok := fields["ignoreTime"]
	if !ok || string(ignoreTime) == "null" || json.Unmarshal(ignoreTime, &options.IgnoreTime) != nil || options.IgnoreTime == "" {
		return options, errMaskFormat
	}
	if defaults, ok := fields["defaultMasks"]; ok {
		if string(defaults) == "null" || json.Unmarshal(defaults, &options.DefaultMasks) != nil {
			return options, errMaskFormat
		}
	}
	valueMasks, ok := fields["valueMasks"]
	if !ok {
		return options, errMaskFormat
	}
	masks, err := maskObject(valueMasks)
	if err != nil {
		return options, errMaskFormat
	}
	for key, value := range masks {
		if string(value) == "null" {
			return options, errMaskFormat
		}
		switch key {
		case "rules":
			if json.Unmarshal(value, &options.ValueMasks.Rules) != nil {
				return options, errMaskFormat
			}
		case "dates":
			if json.Unmarshal(value, &options.ValueMasks.Dates) != nil {
				return options, errMaskFormat
			}
		default:
			return options, errMaskFormat
		}
	}
	return options.Normalize()
}

type maskProfiles map[string]capture.MaskOptions

func readMaskProfiles(dir *os.Root) (maskProfiles, [32]byte, error) {
	items := maskProfiles{}
	var empty [32]byte
	if dir == nil {
		return items, empty, nil
	}
	info, err := dir.Lstat(maskFile)
	if errors.Is(err, os.ErrNotExist) {
		return items, empty, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maskFileLimit {
		return nil, empty, errMaskRead
	}
	file, err := dir.Open(maskFile)
	if err != nil {
		return nil, empty, errMaskRead
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maskFileLimit+1))
	if err != nil || len(data) > maskFileLimit {
		return nil, empty, errMaskRead
	}
	obj, err := maskObject(data)
	if err != nil {
		return nil, empty, errMaskRead
	}
	for name, raw := range obj {
		item, err := maskProfile(raw)
		if !validMaskName(name) || err != nil {
			return nil, empty, errMaskRead
		}
		items[name] = item
	}
	return items, sha256.Sum256(data), nil
}

// Only successful explicit write actions create the file. A private temporary
// file is also the inter-process writer lock; the rename releases it.
func writeMaskProfiles(dir *os.Root, items maskProfiles, expected [32]byte) ([32]byte, error) {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil || len(data) > maskFileLimit {
		return expected, errMaskWrite
	}
	const tmp = maskFile + ".tmp"
	file, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return expected, errMaskWrite
	}
	committed := false
	defer func() {
		if !committed {
			_ = dir.Remove(tmp)
		}
	}()
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if file.Close() != nil || err != nil {
		return expected, errMaskWrite
	}
	if _, current, err := readMaskProfiles(dir); err != nil || current != expected {
		return expected, errMaskStale
	}
	if dir.Rename(tmp, maskFile) != nil {
		return expected, errMaskWrite
	}
	committed = true
	return sha256.Sum256(data), nil
}

// The UI receives an opaque revision, not a hash of the user's rules.
// Different windows cannot silently overwrite one another's changes.
type maskStore struct {
	mu       sync.Mutex
	path     string
	revision string
	digest   [32]byte
}

type maskRequest struct {
	Revision string          `json:"revision"`
	Name     string          `json:"name"`
	Next     string          `json:"next"`
	Profile  json.RawMessage `json:"profile"`
}

type maskReply struct {
	Revision string               `json:"revision,omitempty"`
	Names    []string             `json:"names"`
	Profile  *capture.MaskOptions `json:"profile,omitempty"`
}

func (s *maskStore) handle(action string, req maskRequest) (maskReply, error) {
	var response maskReply
	var profile capture.MaskOptions
	var err error
	if action == "check" || action == "save" || action == "replace" {
		profile, err = maskProfile(req.Profile)
		if err != nil {
			return response, err
		}
		// Temporary use remains possible with a corrupted or unwritable store.
		if action == "check" {
			response.Profile = &profile
			return response, nil
		}
	}
	if action != "list" {
		req.Name = strings.TrimSpace(req.Name)
		req.Next = strings.TrimSpace(req.Next)
		if !validMaskName(req.Name) || action == "rename" && !validMaskName(req.Next) {
			return response, errMaskName
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return response, errMaskRead
	}
	var dir *os.Root
	info, err := os.Lstat(s.path)
	if !errors.Is(err, os.ErrNotExist) {
		if err != nil || !info.IsDir() {
			return response, errMaskRead
		}
		dir, err = os.OpenRoot(s.path)
		if err != nil {
			return response, errMaskRead
		}
		defer dir.Close()
	}
	items, digest, err := readMaskProfiles(dir)
	if err != nil {
		return response, err
	}
	if action != "list" && (s.revision == "" || req.Revision != s.revision || digest != s.digest) {
		return response, errMaskStale
	}
	item, exists := items[req.Name]
	if action != "list" && action != "save" && !exists {
		return response, errMaskStale
	}
	switch action {
	case "list":
	case "load":
		response.Profile = &item
	case "save", "replace":
		if action == "save" && exists {
			return response, errMaskDuplicate
		}
		items[req.Name] = profile
	case "rename":
		if _, ok := items[req.Next]; ok {
			return response, errMaskDuplicate
		}
		delete(items, req.Name)
		items[req.Next] = item
	case "delete":
		delete(items, req.Name)
	default:
		return response, errMaskFormat
	}
	if action != "list" && action != "load" {
		if dir == nil {
			if os.Mkdir(s.path, 0700) != nil {
				return response, errMaskWrite
			}
			dir, err = os.OpenRoot(s.path)
			if err != nil {
				return response, errMaskWrite
			}
			defer dir.Close()
		}
		digest, err = writeMaskProfiles(dir, items, digest)
		if err != nil {
			return response, err
		}
	}
	if s.revision == "" || s.digest != digest {
		s.revision = rand.Text()
		s.digest = digest
	}
	response.Revision = s.revision
	response.Names = slices.Sorted(maps.Keys(items))
	return response, nil
}

func (s *maskStore) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	var req *maskRequest
	if kind != "application/json" || dec.Decode(&req) != nil || req == nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "无效的遮挡设置请求。", http.StatusBadRequest)
		return
	}
	reply, err := s.handle(r.PathValue("action"), *req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}

func maskRoutes(mux *http.ServeMux) {
	store := &maskStore{path: maskDirectory()}
	mux.HandleFunc("POST /api/masks/{action}", store.serve)
}
