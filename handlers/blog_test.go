package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/creever/crawler-api/models"
)

func TestBlogConfigUpdateKeepsMaskedSecrets(t *testing.T) {
	set := blogConfigUpdate(map[string]interface{}{
		"gemini_api_key": settingMask, "mistral_api_key": "new", "anthropic_api_key": "", "default_tone": "Friendly",
		"project_id": "x", "_id": "x", "owner_id": "x", "$where": "x",
	})
	want := bson.M{"mistral_api_key": "new", "anthropic_api_key": "", "default_tone": "Friendly"}
	if len(set) != len(want) {
		t.Fatalf("got %v, want %v", set, want)
	}
	for k, v := range want {
		if set[k] != v {
			t.Errorf("%s = %v, want %v", k, set[k], v)
		}
	}
}

// A user reaches the blog data of their own projects only; secrets never come back.
func TestBlogAccess(t *testing.T) {
	database := testDB(t)
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	alice, bob := bson.NewObjectID(), bson.NewObjectID()
	project, config, post := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	for col, doc := range map[string]interface{}{
		"projects":     models.Project{ID: project, OwnerID: alice, Name: "a", URL: "https://a.example", Active: true},
		"blog_configs": models.BlogConfig{ID: config, ProjectID: project, GeminiAPIKey: "sekret-key", DefaultTone: "Old"},
		"blog_posts":   models.BlogPost{ID: post, ProjectID: project, BlogConfigID: config},
	} {
		if _, err := database.Collection(col).InsertOne(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	configs, posts := NewBlogConfigHandler(database), NewBlogPostHandler(database, nil)
	call := func(user bson.ObjectID, role models.UserRole, method, path, body string) (int, string) {
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Set("user_id", user); c.Set("user_role", role) })
		r.POST("/configs", configs.Create)
		r.GET("/configs", configs.List)
		r.GET("/configs/:id", configs.Get)
		r.PUT("/configs/:id", configs.Update)
		r.DELETE("/configs/:id", configs.Delete)
		r.POST("/generate", posts.Trigger)
		r.GET("/posts", posts.List)
		r.GET("/posts/:id", posts.Get)
		r.DELETE("/posts/:id", posts.Delete)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	cfg, pst := "/configs/"+config.Hex(), "/posts/"+post.Hex()

	for _, r := range [][3]string{
		{"GET", cfg, ""}, {"PUT", cfg, `{"default_tone":"Hacked"}`}, {"DELETE", cfg, ""}, {"GET", pst, ""}, {"DELETE", pst, ""},
		{"POST", "/configs", `{"project_id":"` + project.Hex() + `"}`},
		{"POST", "/generate", `{"blog_config_id":"` + config.Hex() + `","seed_keyword":"x"}`},
	} {
		if code, body := call(bob, models.UserRoleUser, r[0], r[1], r[2]); code != http.StatusNotFound {
			t.Errorf("stranger %s %s: %d %s", r[0], r[1], code, body)
		}
	}
	for _, path := range []string{"/configs", "/posts", "/configs?project_id=" + project.Hex(), "/posts?project_id=" + project.Hex()} {
		if code, body := call(bob, models.UserRoleUser, "GET", path, ""); code != 200 || strings.Contains(body, project.Hex()) {
			t.Errorf("stranger sees %s: %d %s", path, code, body)
		}
		for role, user := range map[models.UserRole]bson.ObjectID{models.UserRoleUser: alice, models.UserRoleAdmin: bob} {
			if _, body := call(user, role, "GET", path, ""); !strings.Contains(body, project.Hex()) || strings.Contains(body, "sekret") {
				t.Errorf("%s list %s: %s", role, path, body)
			}
		}
	}
	code, body := call(alice, models.UserRoleUser, "PUT", cfg, `{"default_tone":"New","gemini_api_key":"`+settingMask+`"}`)
	var got models.BlogConfig
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 200 || got.DefaultTone != "New" || got.GeminiAPIKey != settingMask {
		t.Errorf("owner update: %d %s", code, body)
	}
	if err := database.Collection("blog_configs").FindOne(ctx, bson.M{"_id": config}).Decode(&got); err != nil || got.GeminiAPIKey != "sekret-key" {
		t.Errorf("the stored key changed: %q %v", got.GeminiAPIKey, err)
	}
	if code, _ = call(alice, models.UserRoleUser, "DELETE", pst, ""); code != http.StatusNoContent {
		t.Errorf("owner delete: %d", code)
	}
}
