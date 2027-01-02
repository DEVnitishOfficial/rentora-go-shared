//go:build integration

package files_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apitest"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/files"
)

func send(t *testing.T, ticket files.Ticket, body []byte) int {
	t.Helper()
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	for k, v := range ticket.Fields {
		_ = w.WriteField(k, v)
	}
	part, _ := w.CreateFormFile("file", "id.jpg")
	_, _ = part.Write(body)
	_ = w.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ticket.URL, &form)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestIntegration_UploadViewRemove(t *testing.T) {
	store, id, ctx := apitest.Bucket(t, "documents"), uuid.New(), t.Context()
	ticket, err := store.Upload(ctx, id, "image/jpeg", 5)
	if err != nil {
		t.Fatal(err)
	}
	if status := send(t, ticket, []byte("too large")); status < 400 {
		t.Errorf("another size was accepted: %d", status)
	}
	if arrived, err := store.Uploaded(ctx, id); arrived || err != nil {
		t.Errorf("nothing should be there: %v", err)
	}
	if status := send(t, ticket, []byte("12345")); status >= 300 {
		t.Fatalf("upload: %d", status)
	}
	raw, err := store.Download(ctx, id)
	if err != nil || string(raw) != "12345" {
		t.Fatalf("got %q, %v", raw, err)
	}
	if err := store.SaveReady(ctx, id, []byte("clean")); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveUpload(ctx, id); err != nil {
		t.Fatal(err)
	}
	view := func() (int, string) {
		link, err := store.ViewURL(ctx, id, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		if got := res.Header.Get("Cache-Control"); res.StatusCode == 200 && got != "private, no-store" {
			t.Errorf("the browser may keep the picture: %q", got)
		}
		return res.StatusCode, string(body)
	}
	if status, body := view(); status != 200 || body != "clean" {
		t.Errorf("view: %d %q", status, body)
	}
	for range 2 { // removing again is fine
		if err := store.Remove(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if status, _ := view(); status != 404 {
		t.Errorf("after removal: %d", status)
	}
}
