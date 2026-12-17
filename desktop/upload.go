package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
)

// maxUploadBytes caps one attachment. Files cross from the UI as base64, so
// this also bounds memory.
const maxUploadBytes = 25 << 20

// OutgoingFile is one attachment handed over by the UI.
type OutgoingFile struct {
	Name string `json:"name"`
	Mime string `json:"mime"`
	Data string `json:"data"` // base64
}

func (f OutgoingFile) decode() (name, mimeType string, data []byte, err error) {
	data, err = base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		return "", "", nil, errors.New("couldn't read the attachment")
	}
	if len(data) == 0 {
		return "", "", nil, errors.New("the attachment is empty")
	}
	if len(data) > maxUploadBytes {
		return "", "", nil, fmt.Errorf("%s is larger than 25 MB", f.Name)
	}
	name = filepath.Base(strings.TrimSpace(f.Name))
	mimeType = strings.TrimSpace(f.Mime)
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(name))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if name == "" || name == "." {
		exts, _ := mime.ExtensionsByType(mimeType)
		name = "attachment"
		if len(exts) > 0 {
			name += exts[0]
		}
	}
	return name, mimeType, data, nil
}

// upload reserves a slot with Instinct, sends the bytes to the storage URL it
// hands back, and returns the upload id to attach to a message. The storage
// request carries only the headers Instinct asked for: never our cookies.
func (c *apiClient) upload(ctx context.Context, name, mimeType string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	const q = `mutation ($input: CreateAppChatUploadInput!) {
		createAppChatUpload(input: $input) {
			uploadId uploadUrl uploadMethod uploadHeaders { name value }
		}
	}`
	var d struct {
		R *struct {
			UploadID      string `json:"uploadId"`
			UploadURL     string `json:"uploadUrl"`
			UploadMethod  string `json:"uploadMethod"`
			UploadHeaders []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"uploadHeaders"`
		} `json:"createAppChatUpload"`
	}
	in := map[string]any{"mimeType": mimeType, "byteSize": len(data), "sha256": base64.StdEncoding.EncodeToString(sum[:]), "filename": name}
	if err := c.gql(ctx, q, map[string]any{"input": in}, &d); err != nil {
		return "", err
	}
	if d.R == nil || d.R.UploadID == "" || d.R.UploadURL == "" {
		return "", errors.New("Instinct didn't accept the attachment")
	}
	u, err := url.Parse(d.R.UploadURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("Instinct returned an upload address we won't use")
	}
	method := strings.ToUpper(d.R.UploadMethod)
	if method == "" {
		method = "PUT"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := fhttp.NewRequestWithContext(ctx, method, d.R.UploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(data))
	hasType := false
	for _, h := range d.R.UploadHeaders {
		req.Header.Set(h.Name, h.Value)
		hasType = hasType || strings.EqualFold(h.Name, "content-type")
	}
	if !hasType {
		req.Header.Set("content-type", mimeType)
	}
	resp, err := c.long.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("the upload timed out")
		}
		return "", fmt.Errorf("couldn't upload %s: %w", name, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("couldn't upload %s (storage said %d %s)", name, resp.StatusCode, truncate(body, 120))
	}
	return d.R.UploadID, nil
}
