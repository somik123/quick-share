package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/images"
	"github.com/somik123/quick-share/backend/internal/store"
)

const mb = 1 << 20

// inlineImageTypes are the only types ever shown in the page; everything else downloads.
var inlineImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// cleanFileName keeps a safe display name: no folders, no control characters, at most 200 characters.
func cleanFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base("/" + name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.Trim(name, "."))
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "")
	}
	if utf8.RuneCountInString(name) > 200 {
		ext := filepath.Ext(name)
		if utf8.RuneCountInString(ext) > 20 {
			ext = ""
		}
		runes := []rune(strings.TrimSuffix(name, ext))
		name = string(runes[:200-utf8.RuneCountInString(ext)]) + ext
	}
	if name == "" || name == "/" {
		name = "file"
	}
	return name
}

// uploadFile takes one file as multipart/form-data. Fields before the file part:
//   - kind: "image" (checked, resized, metadata stripped) or "file" (stored as it is)
//   - encrypted: "1" when the browser encrypted the file (the server can't look inside)
//   - image: "1" with encrypted, when the encrypted content is a picture (the browser shows it)
func (a *App) uploadFile(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}
	maxBytes := a.cfg().MaxFileMB * mb
	if r.ContentLength > maxBytes+mb {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Files can be at most "+itoa(int(a.cfg().MaxFileMB))+" MB.")
		return
	}
	estimate := max(r.ContentLength, 0)
	if msg := a.quotaProblem(t, estimate); msg != "" {
		writeError(w, http.StatusInsufficientStorage, "storage_full", msg)
		return
	}
	if !a.Guard.Exempt(ip) && !a.Guard.UploadMB.Check(ip.String(), float64(estimate)/mb) {
		a.Guard.Strike(ip, "upload volume")
		tooMany(w, time.Hour)
		return
	}

	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(time.Hour))
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+mb)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_upload", "Send the file as multipart/form-data.")
		return
	}

	fields := map[string]string{}
	var tmpPath, origName string
	var size int64
	defer func() {
		if tmpPath != "" {
			os.Remove(tmpPath)
		}
	}()
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_upload", "Upload was cut off or malformed.")
			return
		}
		if part.FormName() != "file" {
			v, _ := io.ReadAll(io.LimitReader(part, 64))
			fields[part.FormName()] = string(v)
			continue
		}
		if tmpPath != "" {
			writeError(w, http.StatusBadRequest, "bad_upload", "Send one file per upload.")
			return
		}
		origName = cleanFileName(part.FileName())
		tmpPath, size, err = a.saveTemp(part, maxBytes)
		if errors.Is(err, errTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Files can be at most "+itoa(int(a.cfg().MaxFileMB))+" MB.")
			return
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Files can be at most "+itoa(int(a.cfg().MaxFileMB))+" MB.")
				return
			}
			writeError(w, http.StatusBadRequest, "bad_upload", "Upload was cut off.")
			return
		}
	}
	if tmpPath == "" {
		writeError(w, http.StatusBadRequest, "no_file", "No file in the upload.")
		return
	}
	if size == 0 {
		writeError(w, http.StatusBadRequest, "empty_file", "The file is empty.")
		return
	}
	if msg := a.quotaProblem(t, size); msg != "" {
		writeError(w, http.StatusInsufficientStorage, "storage_full", msg)
		return
	}
	a.Guard.Allow(a.Guard.UploadMB, ip, "upload volume", float64(size)/mb)

	encrypted := fields["encrypted"] == "1"
	f := &store.File{
		ID: auth.RandomID(16), TopicID: t.ID, OriginalName: origName, StoredName: auth.RandomHex(16),
		Size: size, Encrypted: encrypted, CreatedAt: a.Now().Unix(), IP: ip.String(),
		ExpiresAt: a.Now().Add(time.Duration(a.cfg().OrphanFileMinutes) * time.Minute).Unix(),
	}
	finalTmp := tmpPath
	switch {
	case encrypted:
		f.MIME = "application/octet-stream"
		f.IsImage = fields["image"] == "1"
	case fields["kind"] == "image":
		processed := tmpPath + ".img"
		res, err := images.Process(tmpPath, processed, images.Options{
			Resize: a.cfg().ImageResize, MaxPx: a.cfg().ImageMaxPx, JPEGQuality: a.cfg().ImageJPEGQuality,
			StripMetadata: a.cfg().ImageStripMetadata, MaxSourcePixels: a.cfg().ImageMaxSourceMPixel * 1_000_000,
		})
		switch {
		case errors.Is(err, images.ErrNotImage):
			writeError(w, http.StatusBadRequest, "not_image", "That isn't a PNG, JPEG, GIF or WebP picture. Attach it as a file instead.")
			return
		case errors.Is(err, images.ErrTooLarge):
			writeError(w, http.StatusBadRequest, "image_too_big", "That picture has too many pixels. Attach it as a file instead.")
			return
		case err != nil:
			a.serverError(w, r, err)
			return
		}
		if res.Changed {
			defer os.Remove(processed)
			finalTmp = processed
			st, err := os.Stat(processed)
			if err != nil {
				a.serverError(w, r, err)
				return
			}
			f.Size = st.Size()
			if ext := strings.ToLower(filepath.Ext(f.OriginalName)); ext != res.Ext && !(ext == ".jpeg" && res.Ext == ".jpg") {
				f.OriginalName = strings.TrimSuffix(f.OriginalName, filepath.Ext(f.OriginalName)) + res.Ext
			}
		}
		f.MIME, f.IsImage, f.Width, f.Height = res.MIME, true, res.Width, res.Height
	default:
		f.MIME = sniffFile(tmpPath)
		f.IsImage = inlineImageTypes[f.MIME]
	}

	dest := a.Store.FilePath(f.StoredName)
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := os.Rename(finalTmp, dest); err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.Store.AddFile(f); err != nil {
		os.Remove(dest)
		a.serverError(w, r, err)
		return
	}
	a.Log.Info("file uploaded", "topic", t.Name, "id", f.ID, "size", f.Size, "image", f.IsImage, "encrypted", encrypted,
		"ip", ip.String())
	writeJSON(w, http.StatusCreated, f)
}

var errTooLarge = errors.New("file too large")

// saveTemp streams a file part to FILES_DIR/tmp (same volume, so it can be renamed into place).
func (a *App) saveTemp(src io.Reader, maxBytes int64) (string, int64, error) {
	dir := filepath.Join(a.cfg().FilesDir, "tmp")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, err
	}
	f, err := os.CreateTemp(dir, "up-*")
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, io.LimitReader(src, maxBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBytes {
		err = errTooLarge
	}
	if err != nil {
		os.Remove(f.Name())
		return "", 0, err
	}
	return f.Name(), n, nil
}

func sniffFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	t := http.DetectContentType(head[:n])
	if base, _, err := mime.ParseMediaType(t); err == nil {
		return base
	}
	return "application/octet-stream"
}

// quotaProblem returns why adding size bytes isn't allowed ("" = fine).
func (a *App) quotaProblem(t *store.Topic, size int64) string {
	if a.cfg().TopicMaxMB > 0 && t.BytesUsed+size > a.cfg().TopicMaxMB*mb {
		return "This topic's storage is full (" + itoa(int(a.cfg().TopicMaxMB)) + " MB). Delete some files first."
	}
	if a.cfg().StorageMaxMB > 0 {
		total, err := a.Store.TotalFileBytes()
		if err == nil && total+size > a.cfg().StorageMaxMB*mb {
			return "The server's file storage is full. Try again later."
		}
	}
	if a.DiskFree != nil && a.cfg().MinFreeDiskMB > 0 {
		if free := a.DiskFree(a.cfg().FilesDir); free >= 0 && free-size < a.cfg().MinFreeDiskMB*mb {
			return "The server is low on disk space. Try again later."
		}
	}
	return ""
}

func (a *App) downloadFile(w http.ResponseWriter, r *http.Request) {
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}
	id := r.PathValue("id")
	if !fileIDRE.MatchString(id) {
		writeError(w, http.StatusNotFound, "not_found", "No such file.")
		return
	}
	f, err := a.Store.GetFile(t.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "No such file.")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	fh, err := os.Open(a.Store.FilePath(f.StoredName))
	if err != nil {
		a.Log.Error("file missing on disk", "id", f.ID, "err", err)
		writeError(w, http.StatusNotFound, "not_found", "The file is gone.")
		return
	}
	defer fh.Close()

	inline := f.IsImage && !f.Encrypted && inlineImageTypes[f.MIME] && r.URL.Query().Get("download") == ""
	h := w.Header()
	disposition := "attachment"
	if inline {
		disposition = "inline"
		h.Set("Content-Type", f.MIME)
	} else {
		h.Set("Content-Type", "application/octet-stream")
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.OriginalName}))
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", time.Unix(f.CreatedAt, 0), fh)
}
