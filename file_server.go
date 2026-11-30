package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type filePortal struct {
	m *Manager
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

type fileEntry struct {
	Name     string `json:"name"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	SizeText string `json:"sizeText"`
	Modified string `json:"modified"`
	Ext      string `json:"ext"`
	Kind     string `json:"kind"`
}

type listResponse struct {
	Path       string      `json:"path"`
	Parent     string      `json:"parent"`
	Entries    []fileEntry `json:"entries"`
	TotalSize  int64       `json:"totalSize"`
	TotalText  string      `json:"totalText"`
	FileCount  int         `json:"fileCount"`
	DirCount   int         `json:"dirCount"`
	ReadOnly   bool        `json:"readOnly"`
	UploadOnly bool        `json:"uploadOnly"`
	NoDelete   bool        `json:"noDelete"`
}

func newFilePortal(m *Manager) http.Handler {
	return &filePortal{m: m}
}

func (p *filePortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w, status: 200}
	requestPath := r.URL.Path

	sw.Header().Set("X-Content-Type-Options", "nosniff")
	sw.Header().Set("Referrer-Policy", "no-referrer")
	sw.Header().Set("X-Frame-Options", "SAMEORIGIN")
	sw.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'self'")

	s := p.m.config.Get()
	user := ""
	if s.AuthEnabled {
		u, ok := basicAuthOK(r, s.Username, s.Password)
		if !ok {
			sw.Header().Set("WWW-Authenticate", `Basic realm="LumaShare", charset="UTF-8"`)
			http.Error(sw, "需要登录后访问 LumaShare", http.StatusUnauthorized)
			p.logAccess(r, sw.status, user, start)
			return
		}
		user = u
	}

	switch {
	case requestPath == "/" || requestPath == "/index.html":
		serveEmbedded(sw, r, "web/files.html", "text/html; charset=utf-8")
	case strings.HasPrefix(requestPath, "/__assets/"):
		p.serveAsset(sw, r, strings.TrimPrefix(requestPath, "/__assets/"))
	case requestPath == "/__api/info":
		p.handleInfo(sw, r)
	case requestPath == "/__api/list":
		p.handleList(sw, r)
	case requestPath == "/__api/upload":
		p.handleUpload(sw, r)
	case requestPath == "/__api/mkdir":
		p.handleMkdir(sw, r)
	case requestPath == "/__api/rename":
		p.handleRename(sw, r)
	case requestPath == "/__api/delete":
		p.handleDelete(sw, r)
	case strings.HasPrefix(requestPath, "/raw/"):
		p.handleRaw(sw, r, strings.TrimPrefix(requestPath, "/raw/"), false)
	case strings.HasPrefix(requestPath, "/download/"):
		p.handleRaw(sw, r, strings.TrimPrefix(requestPath, "/download/"), true)
	default:
		http.NotFound(sw, r)
	}
	p.logAccess(r, sw.status, user, start)
}

func (p *filePortal) serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	contentTypes := map[string]string{
		"files.css": "text/css; charset=utf-8",
		"files.js":  "text/javascript; charset=utf-8",
	}
	ct, ok := contentTypes[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveEmbedded(w, r, "web/"+name, ct)
}

func (p *filePortal) handleInfo(w http.ResponseWriter, r *http.Request) {
	s := p.m.config.Get()
	info, _ := os.Stat(s.Root)
	modified := ""
	if info != nil {
		modified = info.ModTime().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"name":        appName,
		"nameCN":      appNameCN,
		"version":     appVersion,
		"root":        s.Root,
		"rootName":    filepath.Base(s.Root),
		"modified":    modified,
		"authEnabled": s.AuthEnabled,
		"username":    s.Username,
		"readOnly":    s.ReadOnly,
		"uploadOnly":  s.UploadOnly,
		"noDelete":    s.NoDelete,
	})
}

func (p *filePortal) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiError(w, http.StatusMethodNotAllowed, errors.New("仅支持 GET"))
		return
	}
	s := p.m.config.Get()
	rel, err := cleanRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	local, err := safeJoin(s.Root, rel, false)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	entries, err := os.ReadDir(local)
	if err != nil {
		apiError(w, http.StatusNotFound, fmt.Errorf("无法读取目录: %w", err))
		return
	}
	out := listResponse{
		Path:       rel,
		Parent:     parentRelative(rel),
		Entries:    make([]fileEntry, 0, len(entries)),
		ReadOnly:   s.ReadOnly,
		UploadOnly: s.UploadOnly,
		NoDelete:   s.NoDelete,
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fe := fileEntry{
			Name:     name,
			IsDir:    entry.IsDir(),
			Modified: info.ModTime().Format(time.RFC3339),
			Ext:      strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")),
			Kind:     fileKind(name, entry.IsDir()),
		}
		if !entry.IsDir() {
			fe.Size = info.Size()
			fe.SizeText = humanBytes(info.Size())
			out.TotalSize += info.Size()
			out.FileCount++
		} else {
			fe.SizeText = "文件夹"
			out.DirCount++
		}
		out.Entries = append(out.Entries, fe)
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		if out.Entries[i].IsDir != out.Entries[j].IsDir {
			return out.Entries[i].IsDir
		}
		return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
	})
	out.TotalText = humanBytes(out.TotalSize)
	writeJSON(w, http.StatusOK, out)
}

func (p *filePortal) handleRaw(w http.ResponseWriter, r *http.Request, rel string, attachment bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s := p.m.config.Get()
	if s.UploadOnly {
		http.Error(w, "当前为仅上传模式", http.StatusForbidden)
		return
	}
	rel, err := cleanRelativePath(rel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	local, err := safeJoin(s.Root, rel, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f, err := os.Open(local)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	name := filepath.Base(local)
	if attachment {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	} else {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (p *filePortal) handleUpload(w http.ResponseWriter, r *http.Request) {
	if !requireFileMutation(w, r) {
		return
	}
	s := p.m.config.Get()
	if s.ReadOnly {
		apiError(w, http.StatusForbidden, errors.New("当前为只读模式"))
		return
	}
	rel, err := cleanRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	dir, err := safeJoin(s.Root, rel, false)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		apiError(w, http.StatusBadRequest, errors.New("上传请求格式无效"))
		return
	}
	var uploaded []string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			apiError(w, http.StatusBadRequest, fmt.Errorf("读取上传内容失败: %w", err))
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		name := sanitizeFileName(part.FileName())
		if name == "" {
			_ = part.Close()
			continue
		}
		target := uniqueTarget(dir, name)
		tmp, err := os.CreateTemp(dir, ".luma-upload-*")
		if err != nil {
			_ = part.Close()
			apiError(w, http.StatusInternalServerError, fmt.Errorf("创建临时文件失败: %w", err))
			return
		}
		tmpName := tmp.Name()
		_, copyErr := io.Copy(tmp, part)
		closeErr := tmp.Close()
		_ = part.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpName)
			if copyErr == nil {
				copyErr = closeErr
			}
			apiError(w, http.StatusInternalServerError, fmt.Errorf("写入文件失败: %w", copyErr))
			return
		}
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			apiError(w, http.StatusInternalServerError, fmt.Errorf("保存文件失败: %w", err))
			return
		}
		uploaded = append(uploaded, filepath.Base(target))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": uploaded})
}

func (p *filePortal) handleMkdir(w http.ResponseWriter, r *http.Request) {
	if !requireFileMutation(w, r) {
		return
	}
	s := p.m.config.Get()
	if s.ReadOnly {
		apiError(w, http.StatusForbidden, errors.New("当前为只读模式"))
		return
	}
	var body struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	body.Name = sanitizeFileName(body.Name)
	if body.Name == "" || body.Name == "." || body.Name == ".." {
		apiError(w, http.StatusBadRequest, errors.New("文件夹名称无效"))
		return
	}
	rel, err := cleanRelativePath(body.Path)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	dir, err := safeJoin(s.Root, rel, false)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	target := filepath.Join(dir, body.Name)
	if _, err := safeJoin(s.Root, pathpkg.Join(rel, body.Name), true); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if err := os.Mkdir(target, 0755); err != nil {
		apiError(w, http.StatusConflict, fmt.Errorf("新建文件夹失败: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": body.Name})
}

func (p *filePortal) handleRename(w http.ResponseWriter, r *http.Request) {
	if !requireFileMutation(w, r) {
		return
	}
	s := p.m.config.Get()
	if s.ReadOnly {
		apiError(w, http.StatusForbidden, errors.New("当前为只读模式"))
		return
	}
	if s.NoDelete {
		apiError(w, http.StatusForbidden, errors.New("当前已禁止删除与移动"))
		return
	}
	var body struct {
		Path string `json:"path"`
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	rel, err := cleanRelativePath(body.Path)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	from := sanitizeFileName(body.From)
	to := sanitizeFileName(body.To)
	if from == "" || to == "" || from == "." || to == "." || from == ".." || to == ".." {
		apiError(w, http.StatusBadRequest, errors.New("文件名无效"))
		return
	}
	source, err := safeJoin(s.Root, pathpkg.Join(rel, from), false)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	target, err := safeJoin(s.Root, pathpkg.Join(rel, to), true)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := os.Stat(target); err == nil {
		apiError(w, http.StatusConflict, errors.New("目标名称已存在"))
		return
	}
	if err := os.Rename(source, target); err != nil {
		apiError(w, http.StatusConflict, fmt.Errorf("重命名失败: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": to})
}

func (p *filePortal) handleDelete(w http.ResponseWriter, r *http.Request) {
	if !requireFileMutation(w, r) {
		return
	}
	s := p.m.config.Get()
	if s.ReadOnly {
		apiError(w, http.StatusForbidden, errors.New("当前为只读模式"))
		return
	}
	if s.UploadOnly {
		apiError(w, http.StatusForbidden, errors.New("当前为仅上传模式"))
		return
	}
	if s.NoDelete {
		apiError(w, http.StatusForbidden, errors.New("当前已禁止删除"))
		return
	}
	var body struct {
		Path  string   `json:"path"`
		Names []string `json:"names"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	rel, err := cleanRelativePath(body.Path)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	deleted := 0
	for _, rawName := range body.Names {
		name := sanitizeFileName(rawName)
		if name == "" || name == "." || name == ".." {
			continue
		}
		target, err := safeJoin(s.Root, pathpkg.Join(rel, name), false)
		if err != nil {
			continue
		}
		if target == filepath.Clean(s.Root) {
			continue
		}
		if err := os.RemoveAll(target); err != nil {
			apiError(w, http.StatusInternalServerError, fmt.Errorf("删除 %s 失败: %w", name, err))
			return
		}
		deleted++
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

func requireFileMutation(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, errors.New("仅支持 POST"))
		return false
	}
	if r.Header.Get("X-Luma-File") != "1" {
		apiError(w, http.StatusForbidden, errors.New("缺少请求校验标记"))
		return false
	}
	return true
}

func basicAuthOK(r *http.Request, username, password string) (string, bool) {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return "", false
	}
	userHash := sha256.Sum256([]byte(user))
	expectedUser := sha256.Sum256([]byte(username))
	passHash := sha256.Sum256([]byte(pass))
	expectedPass := sha256.Sum256([]byte(password))
	userOK := subtle.ConstantTimeCompare(userHash[:], expectedUser[:]) == 1
	passOK := subtle.ConstantTimeCompare(passHash[:], expectedPass[:]) == 1
	return user, userOK && passOK
}

func cleanRelativePath(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, "\\", "/")
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("路径包含非法字符")
	}
	clean := pathpkg.Clean("/" + raw)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." {
		clean = ""
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("路径越界")
	}
	return clean, nil
}

func safeJoin(root, rel string, allowMissing bool) (string, error) {
	rel, err := cleanRelativePath(rel)
	if err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(rootAbs, filepath.FromSlash(rel))
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if !withinPath(rootAbs, targetAbs) {
		return "", errors.New("路径越界")
	}
	checkPath := targetAbs
	if allowMissing {
		checkPath = filepath.Dir(targetAbs)
	}
	rootEval, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	evalPath, err := filepath.EvalSymlinks(checkPath)
	if err != nil {
		if allowMissing || os.IsNotExist(err) {
			return targetAbs, nil
		}
		return "", err
	}
	if !withinPath(rootEval, evalPath) {
		return "", errors.New("目标路径指向共享目录之外")
	}
	return targetAbs, nil
}

func withinPath(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func sanitizeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	if name == "." || name == ".." {
		return ""
	}
	return name
}

func uniqueTarget(dir, name string) string {
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext))
}

func parentRelative(rel string) string {
	if rel == "" {
		return ""
	}
	parent := pathpkg.Dir(rel)
	if parent == "." || parent == "/" {
		return ""
	}
	return strings.TrimPrefix(parent, "/")
}

func fileKind(name string, isDir bool) string {
	if isDir {
		return "folder"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "avif", "heic":
		return "image"
	case "mp4", "mkv", "mov", "avi", "webm", "flv", "wmv":
		return "video"
	case "mp3", "flac", "wav", "aac", "ogg", "m4a":
		return "audio"
	case "pdf":
		return "pdf"
	case "zip", "rar", "7z", "tar", "gz", "bz2", "xz":
		return "archive"
	case "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt", "md", "csv", "rtf":
		return "document"
	case "exe", "msi", "apk", "dmg", "iso":
		return "package"
	case "go", "js", "ts", "py", "rs", "java", "c", "cpp", "h", "json", "xml", "yaml", "yml", "html", "css", "sh", "ps1":
		return "code"
	default:
		return "file"
	}
}

func (p *filePortal) logAccess(r *http.Request, status int, user string, started time.Time) {
	host, _, _ := strings.Cut(r.RemoteAddr, ":")
	if user == "" {
		user = "-"
	}
	path := r.URL.RequestURI()
	if len(path) > 600 {
		path = path[:600]
	}
	p.m.accessLogger.Printf("%s %s %s %s %d %s", host, r.Method, path, user, status, time.Since(started).Round(time.Millisecond))
}

func parsePort(raw string) int {
	n, _ := strconv.Atoi(raw)
	return n
}
