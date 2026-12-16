package matrix

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// AttachmentKind maps a MIME type onto the Matrix message type. Unknown
// types become m.file, which every server accepts without special handling.
func AttachmentKind(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "m.image"
	case strings.HasPrefix(mimeType, "video/"):
		return "m.video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "m.audio"
	default:
		return "m.file"
	}
}

// GuessMimeType prefers the extension and falls back to sniffing the bytes,
// because a homeserver uses the declared type for download Content-Type.
func GuessMimeType(filename string, data []byte) string {
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
		if v := mime.TypeByExtension(ext); v != "" {
			if i := strings.IndexByte(v, ';'); i >= 0 {
				v = v[:i]
			}
			return strings.TrimSpace(v)
		}
	}
	if v := http.DetectContentType(data); v != "" {
		return v
	}
	return "application/octet-stream"
}

// SendAttachment uploads a local file and sends the corresponding media
// event. It shares the optimistic echo and idempotent retry path of Send.
// When the room is encrypted the crypto layer prepares an encrypted file
// and an m.room.encrypted event instead of a plaintext media event.
func (s *Session) SendAttachment(ctx context.Context, roomID, path string) error {
	return s.SendAttachmentWithProgress(ctx, roomID, path, nil)
}

// SendAttachmentWithProgress is the cancellable counterpart of SendAttachment.
// The caller owns the context; cancel() stops an in-flight upload and the
// optimistic row is marked failed so the UI can offer a retry.
func (s *Session) SendAttachmentWithProgress(ctx context.Context, roomID, path string,
	onProgress func(sent, total int64)) error {
	return s.SendAttachmentWithTxn(ctx, roomID, path, onProgress, nil)
}

// SendAttachmentWithTxn is SendAttachmentWithProgress plus a hook that reports
// the transaction ID of the optimistic row. The UI uses it to bind a progress
// bar and a per-item cancel action to the exact row the user sees.
func (s *Session) SendAttachmentWithTxn(ctx context.Context, roomID, path string,
	onProgress func(sent, total int64), onTxn func(string)) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取文件失败: %w", err)
	}
	if len(data) > maxMediaBytes {
		return fmt.Errorf("文件超过 %d MB 上限", maxMediaBytes>>20)
	}
	filename := filepath.Base(path)
	mimeType := GuessMimeType(filename, data)
	kind := AttachmentKind(mimeType)

	txn := s.nextTxn()
	preview := &Attachment{Kind: kind, Filename: filename, MimeType: mimeType, Size: int64(len(data))}
	s.Store.AddLocalAttachment(roomID, preview, txn)
	if onTxn != nil {
		onTxn(txn)
	}

	resolve := func(eventID string) {
		s.Store.ResolveLocalAttachment(roomID, txn, eventID, preview)
	}
	fail := func(err error) error {
		s.Store.FailLocal(roomID, txn)
		return err
	}

	if s.crypto != nil && s.crypto.RoomEncrypted(roomID) {
		content, err := s.crypto.EncryptAttachment(ctx, roomID, filename, mimeType, kind, data,
			func(name, contentType string, bytes []byte) (string, error) {
				return s.Client.UploadWithProgress(ctx, name, contentType, bytes, onProgress)
			}, preview)
		if err != nil {
			return fail(fmt.Errorf("加密附件失败: %w", err))
		}
		eventID, err := s.Client.SendEvent(ctx, roomID, "m.room.encrypted", content, txn)
		if err != nil {
			return fail(err)
		}
		resolve(eventID)
		return nil
	}

	uri, err := s.Client.UploadWithProgress(ctx, filename, mimeType, data, onProgress)
	if err != nil {
		return fail(fmt.Errorf("上传附件失败: %w", err))
	}
	preview.URI = uri
	content := map[string]any{
		"msgtype": kind, "body": filename, "filename": filename, "url": uri,
		"info": map[string]any{"mimetype": mimeType, "size": len(data)},
	}
	eventID, err := s.Client.SendEvent(ctx, roomID, "m.room.message", content, txn)
	if err != nil {
		return fail(err)
	}
	resolve(eventID)
	return nil
}

// FetchAttachment downloads the bytes for a media message. Encrypted
// attachments are decrypted in place so callers always see cleartext.
func (s *Session) FetchAttachment(ctx context.Context, msg Message, thumbnail bool) ([]byte, string, error) {
	if s.Client == nil {
		return nil, "", fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	a := msg.Attachment
	if a == nil {
		return nil, "", fmt.Errorf("该消息没有附件")
	}
	uri := a.URI
	encFile := a.EncryptedFile
	width, height := 0, 0
	if thumbnail {
		if a.ThumbnailURI == "" {
			return nil, "", fmt.Errorf("该附件没有缩略图")
		}
		uri = a.ThumbnailURI
		encFile = a.ThumbnailFile
		width, height = 320, 240
	}
	if uri == "" {
		return nil, "", fmt.Errorf("附件 URI 无效")
	}
	data, contentType, err := s.Client.DownloadMedia(ctx, uri, width, height)
	if err != nil {
		return nil, "", err
	}
	if len(encFile) > 0 {
		if s.crypto == nil {
			return nil, "", fmt.Errorf("附件已加密，但当前未启用端到端加密")
		}
		plain, err := s.crypto.DecryptAttachment(data, encFile)
		if err != nil {
			return nil, "", fmt.Errorf("解密附件失败: %w", err)
		}
		data = plain
		if !thumbnail && a.MimeType != "" {
			contentType = a.MimeType
		}
	}
	if contentType == "" {
		contentType = a.MimeType
	}
	return data, contentType, nil
}
