package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const mediaPrefix = "/_matrix/media/v3"

// authenticatedMediaPrefix is the Matrix 1.11 (MSC3916) endpoint. Recent
// homeservers mark new uploads as "authenticated" and return 404 for the
// legacy /_matrix/media/v3/download path, so this one must be tried first.
const authenticatedMediaPrefix = "/_matrix/client/v1/media"

// maxMediaBytes bounds both uploads and downloads. Message attachments are
// not a file-sync protocol; refusing huge blobs keeps memory predictable.
const maxMediaBytes = 32 << 20

// ParseMXC splits an mxc:// URI into its origin server and opaque media id.
// Both halves become URL path segments, so rejecting separators and
// dot-segments here prevents path traversal against the media endpoint.
func ParseMXC(uri string) (serverName, mediaID string, err error) {
	if !strings.HasPrefix(uri, "mxc://") {
		return "", "", fmt.Errorf("不是合法的 mxc:// URI: %q", uri)
	}
	rest := strings.TrimPrefix(uri, "mxc://")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("mxc:// URI 缺少服务器名或媒体 ID: %q", uri)
	}
	serverName, mediaID = parts[0], parts[1]
	if strings.ContainsAny(serverName, "/\\?#") || serverName == "." || serverName == ".." ||
		strings.ContainsAny(mediaID, "/\\?#") || mediaID == "." || mediaID == ".." {
		return "", "", fmt.Errorf("mxc:// URI 含非法字符: %q", uri)
	}
	return serverName, mediaID, nil
}

// Upload stores bytes on the homeserver and returns its content_uri. The
// filename only travels as a query parameter; the content type is the raw
// POST content type required by the media spec.
func (c *Client) Upload(ctx context.Context, filename, contentType string, data []byte) (string, error) {
	return c.UploadWithProgress(ctx, filename, contentType, data, nil)
}

// progressReader reports bytes actually consumed by the HTTP transport. The
// callback runs on the upload goroutine, so callers must only update state
// they own (never the widget tree directly).
type progressReader struct {
	r    io.Reader
	fn   func(sent, total int64)
	sent int64
	cap  int64
}

// Len is the unread byte count, matching bytes.Reader's convention. doBytes
// uses it to set an explicit Content-Length instead of chunked encoding.
func (p *progressReader) Len() int {
	return int(p.cap - p.sent)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.sent += int64(n)
		if p.fn != nil {
			p.fn(p.sent, p.cap)
		}
	}
	return n, err
}

// UploadWithProgress streams the same POST as Upload while reporting progress.
func (c *Client) UploadWithProgress(ctx context.Context, filename, contentType string,
	data []byte, onProgress func(sent, total int64)) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("不能上传空文件")
	}
	if len(data) > maxMediaBytes {
		return "", fmt.Errorf("文件超过 %d MB 上限", maxMediaBytes>>20)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	q := url.Values{}
	if filename != "" {
		q.Set("filename", filename)
	}
	path := mediaPrefix + "/upload"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	reader := io.Reader(&progressReader{r: bytes.NewReader(data), fn: onProgress, cap: int64(len(data))})
	raw, _, err := c.doBytes(ctx, http.MethodPost, path, contentType, reader, maxJSONBytes)
	if err != nil {
		return "", err
	}
	var out struct {
		ContentURI string `json:"content_uri"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析上传响应失败: %w", err)
	}
	if _, _, err := ParseMXC(out.ContentURI); err != nil {
		return "", fmt.Errorf("上传响应缺少合法 content_uri: %w", err)
	}
	return out.ContentURI, nil
}

// DownloadMedia fetches the bytes behind an mxc:// URI. width/height > 0
// asks the server for a scaled thumbnail instead of the original bytes.
// Encrypted attachments must be decrypted by the caller using the event's
// file object: the media endpoint only ever serves ciphertext.
func (c *Client) DownloadMedia(ctx context.Context, uri string, width, height int) ([]byte, string, error) {
	serverName, mediaID, err := ParseMXC(uri)
	if err != nil {
		return nil, "", err
	}
	tail := url.PathEscape(serverName) + "/" + url.PathEscape(mediaID)
	q := url.Values{}
	if width > 0 && height > 0 {
		q.Set("width", fmt.Sprint(width))
		q.Set("height", fmt.Sprint(height))
		q.Set("method", "scale")
	}
	suffix := ""
	if enc := q.Encode(); enc != "" {
		suffix = "?" + enc
	}
	kind := "download"
	if width > 0 && height > 0 {
		kind = "thumbnail"
	}
	paths := []string{
		authenticatedMediaPrefix + "/" + kind + "/" + tail + suffix,
		mediaPrefix + "/" + kind + "/" + tail + suffix,
	}
	var lastErr error
	for i, path := range paths {
		data, header, err := c.doBytes(ctx, http.MethodGet, path, "", nil, maxMediaBytes)
		if err == nil {
			if int64(len(data)) == maxMediaBytes {
				return nil, "", fmt.Errorf("媒体超过 %d MB 上限", maxMediaBytes>>20)
			}
			return data, header.Get("Content-Type"), nil
		}
		lastErr = err
		// Only fall back when the endpoint itself is unavailable (older
		// servers) or the legacy path refuses authenticated media. A real
		// download failure must not be masked by a second request.
		var me *MatrixError
		if !errors.As(err, &me) || (me.Status != 404 && me.Status != 401 &&
			me.Code != "M_UNRECOGNIZED") || i == len(paths)-1 {
			return nil, "", err
		}
	}
	return nil, "", lastErr
}
