package microwakeword

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/Tater-Echo-Firmware/internal/clock"
)

func TestPackageHTTPClientUsesBuildTimeTLSFloor(t *testing.T) {
	previous := clock.BuildUnix
	t.Cleanup(func() { clock.BuildUnix = previous })
	// A build timestamp ahead of the test host simulates an Echo whose wall
	// clock is years behind the firmware it is running.
	built := time.Now().Add(time.Hour).Truncate(time.Second)
	clock.BuildUnix = strconv.FormatInt(built.Unix(), 10)

	client := packageHTTPClient(time.Second)
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || transport.TLSClientConfig.Time == nil {
		t.Fatal("wake-model HTTP client has no TLS verification clock")
	}
	if got := transport.TLSClientConfig.Time(); !got.Equal(built) {
		t.Fatalf("TLS verification time = %s, want build floor %s", got, built)
	}
}

func TestInstallPackageURLDownloadsValidatedAtomicPackage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	raw, err := os.ReadFile(filepath.Join("models", "hey_tater.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["model"] = "model.tflite"
	raw, _ = json.Marshal(manifest)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wake.json":
			_, _ = w.Write(raw)
		case "/model.tflite":
			_, _ = w.Write([]byte{8, 0, 0, 0, 'T', 'F', 'L', '3', 1, 2, 3, 4})
		default:
			http.NotFound(w, r)
		}
	}))
	packageName, err := InstallPackageURL(context.Background(), server.URL+"/wake.json")
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	installed, err := os.ReadFile(filepath.Join(dir, packageName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(installed)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Model != packageName+".tflite" {
		t.Fatalf("installed model = %q", parsed.Model)
	}
	if _, err := InstallPackageURL(context.Background(), server.URL+"/wake.json"); err != nil {
		t.Fatalf("cached package required network: %v", err)
	}
}

func TestInstallPackageURLResolvesRemoteModelReferences(t *testing.T) {
	const manifestPath = "/api/wake_word_library/hey_jarvis/manifest.json"
	const modelPath = "/api/wake_word_library/hey_jarvis/runs/20261124T054546_527801_0000-full/artifacts/hey_jarvis.tflite"
	modelBody := []byte{8, 0, 0, 0, 'T', 'F', 'L', '3', 1, 2, 3, 4}
	for _, reference := range []string{
		"absolute", "relative", "root relative", "redirected manifest",
	} {
		t.Run(reference, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TATER_MWW_DIR", dir)
			manifest := mustManifest(t)
			manifest.WakeWord = "hey jarvis"
			manifest.Label = "Hey Jarvis"
			modelRequests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/wake.json":
					http.Redirect(w, r, manifestPath, http.StatusFound)
				case manifestPath:
					_ = json.NewEncoder(w).Encode(manifest)
				case modelPath:
					modelRequests++
					if got := r.URL.Query().Get("token"); got != "model-token" {
						t.Errorf("model token = %q", got)
					}
					_, _ = w.Write(modelBody)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			manifestURL := server.URL + manifestPath
			switch reference {
			case "absolute":
				manifest.Model = server.URL + modelPath + "?token=model-token"
			case "root relative":
				manifest.Model = modelPath + "?token=model-token"
			default:
				manifest.Model = "runs/20261124T054546_527801_0000-full/artifacts/hey_jarvis.tflite?token=model-token"
				if reference == "redirected manifest" {
					manifestURL = server.URL + "/wake.json"
				}
			}
			packageName, err := InstallPackageURL(context.Background(), manifestURL)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := ReadPackageManifest(packageName)
			if err != nil {
				t.Fatal(err)
			}
			if installed.Model != packageName+".tflite" || installed.WakeWord != manifest.WakeWord || installed.Micro != manifest.Micro {
				t.Fatalf("installed manifest = %+v", installed)
			}
			model, err := os.ReadFile(filepath.Join(dir, installed.Model))
			if err != nil || !bytes.Equal(model, modelBody) {
				t.Fatalf("installed model = %x, %v", model, err)
			}
			if modelRequests != 1 {
				t.Fatalf("model requests = %d, want 1", modelRequests)
			}
			server.Close()
			if _, err := InstallPackageURL(context.Background(), manifestURL); err != nil {
				t.Fatalf("cached package required network: %v", err)
			}
		})
	}
}

func TestInstallPackageURLRejectsInvalidRemotePackages(t *testing.T) {
	for _, tc := range []struct {
		name       string
		model      string
		sampleRate int
		modelBody  []byte
		trailing   string
		want       string
	}{
		{name: "local file URL", model: "file:///tmp/wake.tflite", want: "http:// or https://"},
		{name: "unsupported scheme", model: "ftp://models.test/wake.tflite", want: "http:// or https://"},
		{name: "invalid URL", model: "https://models.test/%zz.tflite", want: "invalid model URL"},
		{name: "wrong extension", model: "https://models.test/wake.onnx", want: ".tflite"},
		{name: "incompatible audio", model: "/wake.tflite", sampleRate: 8000, want: "sample_rate"},
		{name: "invalid model bytes", model: "/wake.tflite", modelBody: []byte("not a model"), want: "not a TFLite"},
		{name: "trailing JSON", model: "/wake.tflite", trailing: "{}", want: "multiple JSON values"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TATER_MWW_DIR", dir)
			manifest := mustManifest(t)
			manifest.Model = tc.model
			if tc.sampleRate != 0 {
				manifest.SampleRate = tc.sampleRate
			}
			raw, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/wake.json" {
					_, _ = w.Write(append(raw, tc.trailing...))
					return
				}
				if r.URL.Path == "/wake.tflite" && tc.modelBody != nil {
					_, _ = w.Write(tc.modelBody)
					return
				}
				t.Errorf("unexpected download: %s", r.URL)
				http.NotFound(w, r)
			}))
			defer server.Close()
			_, err = InstallPackageURL(context.Background(), server.URL+"/wake.json")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("install error = %v, want %q", err, tc.want)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 0 {
				t.Fatalf("invalid package left files: %v, %v", files, err)
			}
		})
	}
}

func TestInstallPackageURLRevisionRefreshesStableURL(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	raw, err := os.ReadFile(filepath.Join("models", "hey_tater.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["model"] = "model.tflite"
	raw, _ = json.Marshal(manifest)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/wake.json" {
			_, _ = w.Write(raw)
			return
		}
		if r.URL.Path == "/model.tflite" {
			_, _ = w.Write([]byte{8, 0, 0, 0, 'T', 'F', 'L', '3', byte(requests)})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	first, err := InstallPackageURLRevision(context.Background(), server.URL+"/wake.json", "revision-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := InstallPackageURLRevision(context.Background(), server.URL+"/wake.json", "revision-2")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("revision change reused package %q", first)
	}
	if requests != 6 {
		t.Fatalf("network requests = %d, want two manifest/model/bundle probes", requests)
	}
	if _, err := InstallPackageURLRevision(context.Background(), server.URL+"/wake.json", "revision-2"); err != nil {
		t.Fatal(err)
	}
	if requests != 7 {
		t.Fatalf("cached revision should only re-probe its optional bundle: %d", requests)
	}
}

func TestInstallPackageURLInstallsVerifiedOWWCompanion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	manifestBody, err := os.ReadFile(filepath.Join("models", "hey_tater.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestBody, &manifest); err != nil {
		t.Fatal(err)
	}
	// The bundle hash covers the published URL reference, before the installer
	// replaces it with a cache filename.
	manifest["model"] = "/wake.tflite"
	manifestBody, _ = json.Marshal(manifest)
	modelBody := []byte{8, 0, 0, 0, 'T', 'F', 'L', '3', 1, 2, 3, 4}
	metadataBody := []byte("{\"format\":\"openwakeword\"}\n")
	classifierBody := []byte{0x08, 0x07, 'o', 'n', 'n', 'x'}
	bundle := WakeBundle{
		SchemaVersion: 1,
		Type:          "tater_wake_word_bundle",
		WakeWord:      "hey tater",
		Key:           "hey_tater",
		MicroWakeWord: BundleMicroWakeWord{
			Manifest: "wake.json", Model: "wake.tflite",
			ManifestSHA256: companionDigest(manifestBody),
			ModelSHA256:    companionDigest(modelBody),
		},
		OpenWakeWord: BundleOpenWakeWord{
			Metadata: "wake.oww.json", MetadataSHA256: companionDigest(metadataBody),
			RecommendedThreshold: 0.93, RecommendedPatience: 3,
			Artifacts: map[string]BundleArtifact{
				"onnx": {File: "wake.oww.onnx", SHA256: companionDigest(classifierBody), SizeBytes: int64(len(classifierBody))},
			},
		},
	}
	bundleBody, _ := json.Marshal(bundle)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		files := map[string][]byte{
			"/wake.json":             manifestBody,
			"/wake.tflite":           modelBody,
			"/wake.wake-bundle.json": bundleBody,
			"/wake.oww.json":         metadataBody,
			"/wake.oww.onnx":         classifierBody,
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()

	packageName, err := InstallPackageURL(context.Background(), server.URL+"/wake.json")
	if err != nil {
		t.Fatal(err)
	}
	prefix, _ := companionPrefix(packageName)
	for _, name := range []string{
		prefix + CompanionBundleSuffix,
		prefix + CompanionMetadataSuffix,
		prefix + CompanionONNXModelSuffix,
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("companion file %s: %v", name, err)
		}
	}
	if got := CompanionInstallError(packageName); got != "" {
		t.Fatalf("companion install error = %q", got)
	}
	if !CompanionReady(packageName) {
		t.Fatal("verified MWW package did not expose its paired OWW companion")
	}
	if paired, err := PairedCompanionPackage(packageName); err != nil || paired != packageName {
		t.Fatalf("paired package = %q, %v", paired, err)
	}
	if _, err := InstallPackageURL(context.Background(), server.URL+"/wake.json"); err != nil {
		t.Fatal(err)
	}
	if requests != 5 {
		t.Fatalf("network requests = %d, want five initial bundle files and a fully cached second install", requests)
	}
}

func TestInstallPackageURLInstallsBoundaryWithoutOWW(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	manifestBody, err := os.ReadFile(filepath.Join("models", "hey_tater.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestBody, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["model"] = "wake.tflite"
	manifestBody, _ = json.Marshal(manifest)
	modelBody := []byte{8, 0, 0, 0, 'T', 'F', 'L', '3', 1, 2, 3, 4}
	boundaryBody := []byte{8, 0, 0, 0, 'T', 'F', 'L', '3', 5, 6, 7, 8}
	bundle := WakeBundle{
		SchemaVersion: 4, Type: "tater_wake_word_bundle", WakeWord: "hey tater", Key: "hey_tater",
		MicroWakeWord: BundleMicroWakeWord{
			Manifest: "wake.json", Model: "wake.tflite",
			ManifestSHA256: companionDigest(manifestBody), ModelSHA256: companionDigest(modelBody),
		},
		WakeBoundary: BundleWakeBoundary{
			Type: "wake_word_end", Model: "wake.boundary.tflite",
			ModelSHA256: companionDigest(boundaryBody), ModelSizeBytes: int64(len(boundaryBody)),
			ModelFormat: modelFormat, Quantization: quantization, SampleRate: SupportedSampleRate,
			Threshold: 0.8, TensorArenaSize: MinimumNativeArenaSize,
			SearchBeforeMS: 700, SearchAfterMS: 120,
		},
	}
	bundleBody, _ := json.Marshal(bundle)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		files := map[string][]byte{
			"/wake.json": manifestBody, "/wake.tflite": modelBody,
			"/wake.wake-bundle.json": bundleBody, "/wake.boundary.tflite": boundaryBody,
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()

	packageName, err := InstallPackageURL(context.Background(), server.URL+"/wake.json")
	if err != nil {
		t.Fatal(err)
	}
	if !cachedBoundaryValid(packageName) {
		t.Fatal("boundary-only bundle was not installed as a verified cache entry")
	}
	if _, err := InstallPackageURL(context.Background(), server.URL+"/wake.json"); err != nil {
		t.Fatal(err)
	}
	if requests != 4 {
		t.Fatalf("network requests = %d, want four initial files and a fully cached second install", requests)
	}
}

func TestInstallCompanionURLRevisionDoesNotRequireInstalledMWW(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	metadataBody := []byte("{\"format\":\"openwakeword\"}\n")
	classifierBody := []byte{0x08, 0x07, 'o', 'n', 'n', 'x'}
	bundle := WakeBundle{
		SchemaVersion: 1, Type: "tater_wake_word_bundle", WakeWord: "jojo", Key: "jojo",
		MicroWakeWord: BundleMicroWakeWord{
			Manifest: "jojo.json", Model: "jojo.tflite",
			ManifestSHA256: companionDigest([]byte("manifest")), ModelSHA256: companionDigest([]byte("model")),
		},
		OpenWakeWord: BundleOpenWakeWord{
			Metadata: "jojo.oww.json", MetadataSHA256: companionDigest(metadataBody),
			RecommendedThreshold: 0.92, RecommendedPatience: 3,
			Artifacts: map[string]BundleArtifact{
				"onnx": {File: "jojo.oww.onnx", SHA256: companionDigest(classifierBody), SizeBytes: int64(len(classifierBody))},
			},
		},
	}
	bundleBody, _ := json.Marshal(bundle)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		files := map[string][]byte{
			"/jojo.wake-bundle.json": bundleBody,
			"/jojo.oww.json":         metadataBody,
			"/jojo.oww.onnx":         classifierBody,
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	packageName, err := InstallCompanionURLRevision(context.Background(), server.URL+"/jojo.wake-bundle.json", "rev-1")
	if err != nil {
		t.Fatal(err)
	}
	if cachedPackageValid(filepath.Join(dir, packageName+".json"), filepath.Join(dir, packageName+".tflite")) {
		t.Fatal("OWW-only install unexpectedly created an MWW package")
	}
	if !cachedCompanionValid(packageName) {
		t.Fatal("OWW-only companion was not installed as a verified cache entry")
	}
	if _, err := PairedCompanionPackage(packageName); err == nil {
		t.Fatal("OWW-only package was accepted as a paired MWW + OWW package")
	}
}

func TestInstallNanoURLRevisionSelectsAndCachesArchitecture(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TATER_MWW_DIR", dir)
	cnnBody := []byte{0x08, 0x07, 'c', 'n', 'n'}
	gruBody := []byte{0x08, 0x07, 'g', 'r', 'u'}
	bundle := WakeBundle{
		SchemaVersion: 3, Type: "tater_wake_word_bundle", WakeWord: "hey tater", Key: "hey_tater",
		NanoWakeWord: BundleNanoWakeWord{
			DefaultArchitecture: "cnn",
			Variants: map[string]BundleNanoWakeWordVariant{
				"cnn": {
					Architecture: "cnn", Model: "hey_tater.nww.cnn.onnx",
					ModelSHA256: companionDigest(cnnBody), ModelSizeBytes: int64(len(cnnBody)),
					RecommendedThreshold: 0.72, RecommendedPatience: 2,
				},
				"gru": {
					Architecture: "gru", Model: "hey_tater.nww.gru.onnx",
					ModelSHA256: companionDigest(gruBody), ModelSizeBytes: int64(len(gruBody)),
					RecommendedThreshold: 0.76, RecommendedPatience: 3,
				},
			},
		},
	}
	bundleBody, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		files := map[string][]byte{
			"/hey_tater.wake-bundle.json": bundleBody,
			"/hey_tater.nww.cnn.onnx":     cnnBody,
			"/hey_tater.nww.gru.onnx":     gruBody,
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()

	cnnPackage, err := InstallNanoURLRevision(
		context.Background(), server.URL+"/hey_tater.wake-bundle.json", "rev-1", "cnn")
	if err != nil {
		t.Fatal(err)
	}
	if !cachedNanoValid(cnnPackage, "cnn") {
		t.Fatal("CNN model was not installed as a verified NanoWakeWord cache entry")
	}
	if _, err := InstallNanoURLRevision(
		context.Background(), server.URL+"/hey_tater.wake-bundle.json", "rev-1", "cnn"); err != nil {
		t.Fatal(err)
	}
	gruPackage, err := InstallNanoURLRevision(
		context.Background(), server.URL+"/hey_tater.wake-bundle.json", "rev-1", "gru")
	if err != nil {
		t.Fatal(err)
	}
	if cnnPackage == gruPackage {
		t.Fatalf("CNN and GRU reused the same cache identity %q", cnnPackage)
	}
	if !cachedNanoValid(gruPackage, "gru") {
		t.Fatal("GRU model was not installed as a verified NanoWakeWord cache entry")
	}
	if requests != 4 {
		t.Fatalf("network requests = %d, want bundle/model for each architecture and no cached CNN fetch", requests)
	}
}
