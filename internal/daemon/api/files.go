package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	posixpath "path"
	"strconv"
	"strings"
	"time"

	"github.com/EiloPike/Tunno/internal/model"
)

const maxPreviewContentBytes = 2 * 1024 * 1024 // 2MB

func (h *Handler) openFileOp(ctx context.Context, r *http.Request, source, action, cmd string) (*model.ConnectionWithSecret, model.FileOperator, error) {
	cws, err := h.loadConnForOp(ctx, r.PathValue("id"), source, action, cmd, model.ConnSSH, model.ConnFTP)
	if err != nil {
		return nil, nil, err
	}
	fop, err := h.deps.Connector.OpenFileOperator(r.Context(), *cws, h.bastionResolver())
	if err != nil {
		return nil, nil, err
	}
	return cws, fop, nil
}

func (h *Handler) checkFileWriteAllowed(ctx context.Context, cws *model.ConnectionWithSecret, source, action, targetPath string) error {
	if h.deps.Guard == nil {
		return nil
	}
	return h.checkGuardDecision(ctx, cws.Connection, source, action, fmt.Sprintf("%s %s", action, targetPath), h.deps.Guard.CheckFileWrite(cws.Connection, action, targetPath))
}

func (h *Handler) runFileWriteOp(w http.ResponseWriter, r *http.Request, action, targetPath, cmdDesc string, fn func(context.Context, model.FileOperator) (string, error)) {
	source, ctx := sourceFromRequest(r), withRequestCaller(r)
	cws, fop, err := h.openFileOp(ctx, r, source, action, cmdDesc)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	defer fop.Close()

	if err := h.checkFileWriteAllowed(ctx, cws, source, action, targetPath); err != nil {
		writeMappedError(w, err)
		return
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, action, cmdDesc, true)
	if err != nil {
		writeMappedError(w, err)
		return
	}

	start := time.Now()
	out, err := fn(r.Context(), fop)
	elapsed := time.Since(start).Milliseconds()
	status := "success"
	if err != nil {
		status, out = "error", err.Error()
	}
	h.auditConn(ctx, cws.Connection, source, action, cmdDesc, status, approvalStatus, elapsed, out, "", 0)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) handleFilesList(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	_, fop, err := h.openFileOp(withRequestCaller(r), r, sourceFromRequest(r), "file_list", "list "+p)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	defer fop.Close()

	entries, err := fop.List(r.Context(), p)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	if entries == nil {
		entries = []model.FileEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": p, "entries": entries})
}

func (h *Handler) handleFilesUpload(w http.ResponseWriter, r *http.Request) {
	basePath := r.URL.Query().Get("path")
	if basePath == "" {
		basePath = "/"
	}
	exact := r.URL.Query().Get("exact") == "1" || r.URL.Query().Get("exact") == "true"
	source, ctx := sourceFromRequest(r), withRequestCaller(r)

	cws, fop, err := h.openFileOp(ctx, r, source, "sftp_upload", "upload -> "+basePath)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	defer fop.Close()

	if err := h.checkFileWriteAllowed(ctx, cws, source, "sftp_upload", basePath); err != nil {
		writeMappedError(w, err)
		return
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, "sftp_upload", "upload -> "+basePath, true)
	if err != nil {
		writeMappedError(w, err)
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data: "+err.Error(), "BAD_REQUEST")
		return
	}

	type uploadedItem struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		Bytes int64  `json:"bytes"`
	}
	uploaded := []uploadedItem{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeMappedError(w, err)
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		filename := posixpath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		if filename == "" || filename == "." || filename == "/" {
			filename = "upload.bin"
		}
		remotePath := basePath
		if !exact {
			remotePath = posixpath.Join(basePath, filename)
		}
		start := time.Now()
		n, upErr := fop.Upload(r.Context(), remotePath, part)
		_ = part.Close()
		elapsed := time.Since(start).Milliseconds()
		cmd := fmt.Sprintf("upload %s -> %s", filename, remotePath)
		if upErr != nil {
			h.auditConn(ctx, cws.Connection, source, "sftp_upload", cmd, "error", approvalStatus, elapsed, upErr.Error(), "", 0)
			writeMappedError(w, upErr)
			return
		}
		h.auditConn(ctx, cws.Connection, source, "sftp_upload", cmd, "success", approvalStatus, elapsed, fmt.Sprintf("uploaded %d bytes", n), "", 0)
		uploaded = append(uploaded, uploadedItem{Name: filename, Path: remotePath, Bytes: n})
	}
	if len(uploaded) == 0 {
		writeError(w, http.StatusBadRequest, "no file parts found in multipart form", "BAD_REQUEST")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploaded": uploaded})
}

func (h *Handler) handleFilesDownload(w http.ResponseWriter, r *http.Request) {
	remotePath := r.URL.Query().Get("path")
	if remotePath == "" {
		writeError(w, http.StatusBadRequest, "path query parameter is required", "BAD_REQUEST")
		return
	}
	source, ctx := sourceFromRequest(r), withRequestCaller(r)
	cws, fop, err := h.openFileOp(ctx, r, source, "sftp_download", "download "+remotePath)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	defer fop.Close()

	filename := posixpath.Base(remotePath)
	if filename == "" || filename == "/" || filename == "." {
		filename = "download"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))

	start := time.Now()
	n, err := fop.Download(r.Context(), remotePath, w)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "sftp_download", "download "+remotePath, "error", "", elapsed, err.Error(), "", 0)
		if n == 0 {
			w.Header().Del("Content-Disposition")
			writeMappedError(w, err)
		}
		return
	}
	h.auditConn(ctx, cws.Connection, source, "sftp_download", "download "+remotePath, "success", "", elapsed, fmt.Sprintf("downloaded %d bytes", n), "", 0)
}

func (h *Handler) handleFilesReadContent(w http.ResponseWriter, r *http.Request) {
	remotePath := r.URL.Query().Get("path")
	if remotePath == "" {
		writeError(w, http.StatusBadRequest, "path query parameter is required", "BAD_REQUEST")
		return
	}
	_, fop, err := h.openFileOp(withRequestCaller(r), r, sourceFromRequest(r), "file_read", "read "+remotePath)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	defer fop.Close()

	data, err := fop.ReadContent(r.Context(), remotePath, maxPreviewContentBytes+1)
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "too large") || strings.Contains(lower, "exceeds") || strings.Contains(lower, "limit") {
			writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 2MB preview limit; please download instead", "PAYLOAD_TOO_LARGE")
			return
		}
		writeMappedError(w, err)
		return
	}
	if len(data) > maxPreviewContentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 2MB preview limit; please download instead", "PAYLOAD_TOO_LARGE")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": remotePath, "content": string(data), "size": len(data)})
}

func (h *Handler) handleFilesWriteContent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required", "BAD_REQUEST")
		return
	}
	if len(body.Content) > maxPreviewContentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "content exceeds 2MB limit", "PAYLOAD_TOO_LARGE")
		return
	}
	h.runFileWriteOp(w, r, "file_write", body.Path, "write "+body.Path, func(ctx context.Context, fop model.FileOperator) (string, error) {
		if err := fop.WriteContent(ctx, body.Path, []byte(body.Content)); err != nil {
			return "", err
		}
		return fmt.Sprintf("wrote %d bytes", len(body.Content)), nil
	})
}

func (h *Handler) handleFilesMkdir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required", "BAD_REQUEST")
		return
	}
	h.runFileWriteOp(w, r, "file_mkdir", body.Path, "mkdir "+body.Path, func(ctx context.Context, fop model.FileOperator) (string, error) {
		return "", fop.Mkdir(ctx, body.Path)
	})
}

func (h *Handler) handleFilesRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.OldPath == "" || body.NewPath == "" {
		writeError(w, http.StatusBadRequest, "old_path and new_path are required", "BAD_REQUEST")
		return
	}
	desc := fmt.Sprintf("rename %s -> %s", body.OldPath, body.NewPath)
	h.runFileWriteOp(w, r, "file_rename", body.OldPath+" -> "+body.NewPath, desc, func(ctx context.Context, fop model.FileOperator) (string, error) {
		return "", fop.Rename(ctx, body.OldPath, body.NewPath)
	})
}

func (h *Handler) handleFilesDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required", "BAD_REQUEST")
		return
	}
	h.runFileWriteOp(w, r, "file_delete", body.Path, "delete "+body.Path, func(ctx context.Context, fop model.FileOperator) (string, error) {
		return "", fop.Delete(ctx, body.Path)
	})
}

func (h *Handler) handleFilesChmod(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Path == "" || body.Mode == "" {
		writeError(w, http.StatusBadRequest, "path and mode are required", "BAD_REQUEST")
		return
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(body.Mode), 8, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid octal mode: "+body.Mode, "BAD_REQUEST")
		return
	}
	h.runFileWriteOp(w, r, "file_chmod", body.Path, fmt.Sprintf("chmod %s %s", body.Mode, body.Path), func(ctx context.Context, fop model.FileOperator) (string, error) {
		return "", fop.Chmod(ctx, body.Path, uint32(parsed))
	})
}
