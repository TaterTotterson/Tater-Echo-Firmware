package microwakeword

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoomVerifierFollowsInstalledBundle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	base, err := ParseWakeBundle(embeddedDefaultBundle)
	if err != nil {
		t.Fatal(err)
	}
	base.MicroWakeWord.Manifest = ""
	base.MicroWakeWord.ManifestSHA256 = ""
	raw := map[string]any{}
	if err := json.Unmarshal(embeddedDefaultBundle, &raw); err != nil {
		t.Fatal(err)
	}
	raw["micro_wake_word"].(map[string]any)["manifest"] = ""
	raw["micro_wake_word"].(map[string]any)["manifest_sha256"] = ""
	bundle, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"/redirected/bundle":                        bundle,
		"/redirected/" + defaultModelFilename:       embeddedDefaultModel,
		"/redirected/" + defaultBoundaryFilename:    embeddedDefaultBoundary,
		"/redirected/" + defaultVerifierFilename:    embeddedDefaultVerifier,
		"/redirected/" + defaultOWWONNXFilename:     embeddedDefaultOWWONNX,
		"/redirected/" + defaultOWWMetadataFilename: embeddedDefaultOWWMetadata,
		"/redirected/" + defaultNanoCNNFilename:     embeddedDefaultNanoCNN,
		"/redirected/" + defaultNanoGRUFilename:     embeddedDefaultNanoGRU,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/current" {
			http.Redirect(w, r, "/redirected/bundle", http.StatusTemporaryRedirect)
			return
		}
		relative := r.URL.Path
		if name, missing := strings.CutPrefix(relative, "/missing/"); missing {
			if name == defaultVerifierFilename {
				http.NotFound(w, r)
				return
			}
			relative = "/redirected/" + name
		}
		if data, found := files[relative]; found {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	url := server.URL + "/current"
	ctx := context.Background()
	mww, err := InstallPackageURLRevision(ctx, url, "current")
	if err != nil {
		t.Fatal(err)
	}
	paired, err := PairedCompanionPackage(mww)
	if err != nil {
		t.Fatal(err)
	}
	oww, err := InstallCompanionURLRevision(ctx, url, "current")
	if err != nil {
		t.Fatal(err)
	}
	cnn, err := InstallNanoURLRevision(ctx, url, "current", "cnn")
	if err != nil {
		t.Fatal(err)
	}
	gru, err := InstallNanoURLRevision(ctx, url, "current", "gru")
	if err != nil {
		t.Fatal(err)
	}
	for _, load := range []struct{ mode, name string }{
		{"mww", mww}, {"oww", oww}, {"nww-cnn", cnn}, {"nww-gru", gru}, {"mww+oww", paired}, {"mww+nww", mww},
	} {
		t.Run(load.mode, func(t *testing.T) {
			profile, err := readRoomProfile(load.name)
			if err != nil || profile.DetectorSHA256 != base.MicroWakeWord.ModelSHA256 || !BoundaryReady(load.name) {
				t.Fatalf("cannot load matched verifier and boundary: %v", err)
			}
		})
	}

	// An unavailable verifier artifact still permits detector installation.
	delete(files, "/redirected/"+defaultVerifierFilename)
	without, err := InstallPackageURLRevision(ctx, url, "missing-verifier")
	if err != nil || !BoundaryReady(without) || RoomVerifierProfileReady(without) {
		t.Fatalf("optional verifier failure changed the detector package: %v", err)
	}

	delete(raw, "wake_verifier")
	files["/redirected/bundle"], err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	without, err = InstallPackageURLRevision(ctx, url, "no-verifier")
	if err != nil || !BoundaryReady(without) {
		t.Fatalf("bundle without verifier lost its detector or boundary: %v", err)
	}
	verifier, err := OpenRoomVerifier(without)
	if verifier != nil {
		verifier.Close()
	}
	if verifier != nil || !errors.Is(err, ErrRoomVerifierUnavailable) {
		t.Fatalf("bundle without verifier opened a verifier: %v", err)
	}
}

func TestNativeRoomVerifierScoresAudio(t *testing.T) {
	library := os.Getenv("TATER_MWW_LIBRARY")
	if library == "" {
		t.Skip("set TATER_MWW_LIBRARY to the built native runtime")
	}
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	if err := os.Symlink(library, filepath.Join(dir, RuntimeFilename)); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureEmbeddedDefaultPackage(); err != nil {
		t.Fatal(err)
	}
	verifier, err := OpenRoomVerifier(DefaultPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer verifier.Close()
	stats := &RoomVerifierStats{}
	if !verifier.Allows(nil, stats) {
		t.Fatal("an incomplete clip should let the detector continue")
	}
	allowed := verifier.Allows(make([]int16, RoomVerifierSamples), stats)
	report := stats.Status(verifier)
	if report["mode"] != "enforce" || report["observed"] != uint64(1) || report["skipped"] != uint64(1) ||
		report["failures"] != uint64(0) || allowed != (report["last_score"].(float64) >= report["threshold"].(float64)) {
		t.Fatalf("unexpected verifier report: %v", report)
	}

	off := stats.Status(nil)
	if off["mode"] != "off" || off["ready"] != false || off["observed"] != uint64(1) ||
		off["would_reject"] != report["would_reject"] || off["skipped"] != uint64(1) {
		t.Fatalf("turning the verifier off lost its counters or readiness state: %v", off)
	}
	for _, key := range []string{"threshold", "last_score", "last_ms", "arena_bytes"} {
		if _, present := off[key]; present {
			t.Fatalf("off verifier still reports %s: %v", key, off)
		}
	}
}
