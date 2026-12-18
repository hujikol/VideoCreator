package synth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestClientHealthAndValidation422(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			_ = json.NewEncoder(w).Encode(SynthHealth{
				OK:             true,
				OS:             "Windows",
				SampleRate:     48000,
				SFZCount:       12,
				SoundFontCount: 1,
				TotalSounds:    147,
				Binaries: BinaryStatus{
					Abc2Midi:    true,
					SfizzRender: true,
					Fluidsynth:  true,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs":
			var req JobCreateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.ABC == "BAD" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(ValidationError{
					ErrorMsg: "abc2midi failed",
					Stderr:   "Error in line 2: Missing K:",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(JobState{
				JobID:       "abc_test_1",
				Title:       "Test Jazz",
				ABC:         req.ABC,
				DurationSec: 12.5,
				SampleRate:  48000,
				AudioURL:    "/api/jobs/abc_test_1/audio?v=1",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/jobs/abc_test_1/audio":
			_, _ = w.Write([]byte("RIFF\x00\x00\x00\x00WAVEfmt "))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	h, err := c.Health(context.Background())
	if err != nil || !h.OK || h.SFZCount != 12 {
		t.Fatalf("Health failed: %+v err=%v", h, err)
	}

	_, err = c.CreateJob(context.Background(), JobCreateRequest{ABC: "BAD"})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError on 422, got %T: %v", err, err)
	}

	job, err := c.CreateJob(context.Background(), JobCreateRequest{ABC: "X:1\nK:C\nC4|]"})
	if err != nil || job.JobID != "abc_test_1" {
		t.Fatalf("CreateJob failed: %+v err=%v", job, err)
	}

	tmp := filepath.Join(t.TempDir(), "master.wav")
	if err := c.DownloadAudio(context.Background(), job.JobID, tmp); err != nil {
		t.Fatalf("DownloadAudio failed: %v", err)
	}
	raw, _ := os.ReadFile(tmp)
	if string(raw[:4]) != "RIFF" {
		t.Fatalf("unexpected wav bytes: %q", string(raw))
	}
}
