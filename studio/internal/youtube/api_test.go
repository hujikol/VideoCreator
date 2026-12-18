package youtube

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/model"
)

func TestIsInvalidGrantErr(t *testing.T) {
	if isInvalidGrantErr(nil) {
		t.Fatal("expected false for nil error")
	}
	if isInvalidGrantErr(errors.New("youtube quotaExceeded: daily limit reached")) {
		t.Fatal("expected false for unrelated error")
	}

	googleErr := errors.New(`youtube videos.insert: Post "https://youtube.googleapis.com/upload/youtube/v3/videos": auth: cannot fetch token: 400 Response: {"error": "invalid_grant", "error_description": "Token has been expired or revoked."}`)
	if !isInvalidGrantErr(googleErr) {
		t.Fatal("expected true for Google invalid_grant error")
	}
	if !isInvalidGrantErr(errors.New("Token has been expired or revoked")) {
		t.Fatal("expected true for expired or revoked phrase")
	}
}

func TestHandleAuthErrorClearsStaleToken(t *testing.T) {
	tmp := t.TempDir()
	tokenFile := filepath.Join(tmp, "youtube_token.json")
	if err := os.WriteFile(tokenFile, []byte(`{"access_token":"old","refresh_token":"old_ref"}`), 0o600); err != nil {
		t.Fatalf("seed token file: %v", err)
	}

	client := NewClient(&config.Config{SecretsDir: tmp}, nil)

	otherErr := errors.New("network timeout")
	gotOther := client.handleAuthError(otherErr)
	if !errors.Is(gotOther, otherErr) {
		t.Fatalf("expected unrelated error passthrough, got %v", gotOther)
	}
	if _, err := os.Stat(tokenFile); err != nil {
		t.Fatalf("expected token file to remain for non-auth error, stat err: %v", err)
	}

	authErr := errors.New(`oauth2: "invalid_grant" "Token has been expired or revoked."`)
	gotAuth := client.handleAuthError(authErr)
	if gotAuth == nil || !strings.Contains(gotAuth.Error(), "/api/auth/youtube/start") {
		t.Fatalf("expected reconnect instructions in error, got %v", gotAuth)
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale token file to be removed, stat err: %v", err)
	}
}

func TestUploadVideoDefaultsLanguageAndPaidPromotion(t *testing.T) {
	defaultPub := model.PublishConfig{}
	if got := ResolveVideoLanguage(defaultPub); got != "en" {
		t.Fatalf("expected default VideoLanguage 'en', got %q", got)
	}
	if got := ResolvePaidPromotion(defaultPub); got {
		t.Fatalf("expected default PaidPromotion false")
	}
	if got := ResolveCommentModeration(defaultPub); got != "standard" {
		t.Fatalf("expected default CommentModeration 'standard', got %q", got)
	}

	vid := buildUploadVideoPayload("Test Title", "Test Desc", "private", "", []string{"jazz"}, defaultPub)
	if vid.Snippet == nil || vid.Snippet.DefaultLanguage != "en" || vid.Snippet.DefaultAudioLanguage != "en" {
		t.Fatalf("expected Snippet DefaultLanguage and DefaultAudioLanguage == 'en', got %+v", vid.Snippet)
	}
	if vid.Status == nil || vid.Status.SelfDeclaredMadeForKids {
		t.Fatalf("expected non-nil Status with SelfDeclaredMadeForKids=false")
	}

	yes := true
	overridePub := model.PublishConfig{
		VideoLanguage:     "id",
		PaidPromotion:     &yes,
		CommentModeration: "strict",
	}
	if got := ResolveVideoLanguage(overridePub); got != "id" {
		t.Fatalf("expected override VideoLanguage 'id', got %q", got)
	}
	if !ResolvePaidPromotion(overridePub) {
		t.Fatalf("expected override PaidPromotion true")
	}
	if got := ResolveCommentModeration(overridePub); got != "strict" {
		t.Fatalf("expected override CommentModeration 'strict', got %q", got)
	}
	vidOver := buildUploadVideoPayload("Test ID", "Desc", "private", "", nil, overridePub)
	if vidOver.Snippet.DefaultAudioLanguage != "id" {
		t.Fatalf("expected override DefaultAudioLanguage 'id', got %q", vidOver.Snippet.DefaultAudioLanguage)
	}

	noneLangPub := model.PublishConfig{VideoLanguage: "none"}
	if got := ResolveVideoLanguage(noneLangPub); got != "" {
		t.Fatalf("expected 'none' language to resolve empty, got %q", got)
	}
}
