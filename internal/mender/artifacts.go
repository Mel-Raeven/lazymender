package mender

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// ListReleases returns releases (named groups of artifacts) with pagination.
func (c *Client) ListReleases(ctx context.Context, page, perPage int) ([]Release, error) {
	q := pageParams(page, perPage)
	var out []Release
	err := c.get(ctx, "/api/management/v2/deployments/deployments/releases", q, &out)
	return out, err
}

// ListArtifacts returns individual artifacts with pagination.
func (c *Client) ListArtifacts(ctx context.Context, page, perPage int) ([]Artifact, error) {
	q := pageParams(page, perPage)
	var out []Artifact
	err := c.get(ctx, "/api/management/v1/deployments/artifacts", q, &out)
	return out, err
}

// DeleteArtifact removes an artifact by ID.
func (c *Client) DeleteArtifact(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete,
		"/api/management/v1/deployments/artifacts/"+url.PathEscape(id), nil, nil)
}

// UploadProgress reports bytes streamed during an artifact upload.
type UploadProgress func(sent, total int64)

// UploadArtifact streams a .mender file to the server as multipart/form-data.
// description may be empty. progress may be nil.
func (c *Client) UploadArtifact(ctx context.Context, path, description string, progress UploadProgress) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	total := info.Size()

	// Stream through a pipe so we don't buffer the whole artifact in memory.
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)

	go func() {
		var writeErr error
		defer func() { _ = pw.CloseWithError(writeErr) }()

		if writeErr = mw.WriteField("size", fmt.Sprintf("%d", total)); writeErr != nil {
			return
		}
		if description != "" {
			if writeErr = mw.WriteField("description", description); writeErr != nil {
				return
			}
		}
		part, err := mw.CreateFormFile("artifact", filepath.Base(path))
		if err != nil {
			writeErr = err
			return
		}
		src := io.Reader(f)
		if progress != nil {
			src = &progressReader{r: f, total: total, cb: progress}
		}
		if _, writeErr = io.Copy(part, src); writeErr != nil {
			return
		}
		writeErr = mw.Close()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/api/management/v1/deployments/artifacts", pr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeResponse(resp, http.MethodPost, "/deployments/artifacts", nil)
}

type progressReader struct {
	r     io.Reader
	total int64
	sent  int64
	cb    UploadProgress
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.sent += int64(n)
	if p.cb != nil {
		p.cb(p.sent, p.total)
	}
	return n, err
}
