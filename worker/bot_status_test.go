package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.uber.org/zap"

	"github.com/creever/crawler-api/models"
)

func TestBotStatus(t *testing.T) {
	meta := func(v string) string {
		return `<html><head><meta content="` + v + `" name="prerender-status-code"></head><body></body></html>`
	}
	for _, c := range []struct {
		status int
		html   string
		want   int
	}{
		{200, meta("404"), 404}, {200, meta("410"), 410}, {200, meta("200"), 200}, {200, meta("503"), 503},
		{200, meta("x"), 200}, {301, meta("404"), 301}, {200, "<html><body>" + meta("404") + "</body></html>", 200}, {200, "", 200},
	} {
		if got := botStatus(&renderedPage{Status: c.status, HTML: c.html}); got != c.want {
			t.Errorf("botStatus(%d, %q) = %d, want %d", c.status, c.html, got, c.want)
		}
	}
}

// A server error is answered but never replaces the good copy.
func TestServerErrorIsNotCached(t *testing.T) {
	database := integrationDB(t)
	status := "200"
	crawler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Prerender-Status", status)
		_, _ = w.Write([]byte("<html><body>" + status + "</body></html>"))
	}))
	defer crawler.Close()
	p := NewProcessor(database, zap.NewNop(), crawler.URL, nil)
	project := &models.Project{ID: bson.NewObjectID(), UseJS: true}
	ctx, url := context.Background(), "https://a.example/x"
	if _, err := p.RenderToCache(ctx, project, url, models.CacheSourceBot); err != nil {
		t.Fatal(err)
	}
	status = "503"
	entry, err := p.RenderToCache(ctx, project, url, models.CacheSourceBot)
	if err != nil || entry.StatusCode != 503 {
		t.Fatalf("got %+v, %v", entry, err)
	}
	kept, err := LookupCache(ctx, database, project.ID, url)
	if err != nil || kept == nil || kept.StatusCode != 200 {
		t.Errorf("the good copy is gone: %+v, %v", kept, err)
	}
}
