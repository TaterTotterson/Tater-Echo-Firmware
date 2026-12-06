package microwakeword

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/Tater-Echo-Firmware/internal/clock"
)

const packageDownloadTimeout = 12 * time.Second

var companionInstallState struct {
	sync.RWMutex
	errors map[string]string
}

// CompanionInstallError reports why an optional dual-model companion was not
// installed. MWW installation still succeeds so a trainer/server that has not
// published OWW yet can never disable the existing wake word.
func CompanionInstallError(packageName string) string {
	companionInstallState.RLock()
	defer companionInstallState.RUnlock()
	return companionInstallState.errors[packageName]
}

// CompanionReady reports whether packageName has a complete, hash-verified
// openWakeWord companion. Dual mode uses this after MWW installation so it
// cannot silently pair an independently selected OWW phrase with that MWW.
func CompanionReady(packageName string) bool {
	return cachedCompanionValid(packageName)
}

// BoundaryReady reports whether a package has a complete, hash-verified
// wake-end model ready to be kept resident.
func BoundaryReady(packageName string) bool {
	return cachedBoundaryValid(packageName)
}

// PairedCompanionPackage returns packageName only when its MWW package and
// OWW companion are both present and verified under the same cache identity.
// An OWW-only package is deliberately rejected even if its companion is valid.
func PairedCompanionPackage(packageName string) (string, error) {
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		return "", fmt.Errorf("microwakeword: paired companion package is empty")
	}
	dir := PackageDir()
	if !cachedPackageValid(
		filepath.Join(dir, packageName+".json"),
		filepath.Join(dir, packageName+".tflite"),
	) {
		return "", fmt.Errorf("microwakeword: paired companion has no matching MWW package")
	}
	if companionErr := CompanionInstallError(packageName); companionErr != "" {
		return "", fmt.Errorf("microwakeword: paired companion installation failed: %s", companionErr)
	}
	if !cachedCompanionValid(packageName) {
		return "", fmt.Errorf("microwakeword: paired companion is unavailable")
	}
	return packageName, nil
}

func setCompanionInstallError(packageName string, err error) {
	companionInstallState.Lock()
	defer companionInstallState.Unlock()
	if companionInstallState.errors == nil {
		companionInstallState.errors = make(map[string]string)
	}
	if err == nil {
		delete(companionInstallState.errors, packageName)
	} else {
		companionInstallState.errors[packageName] = err.Error()
	}
}

// InstallPackageURL downloads and validates a Tater/ESPHome microWakeWord
// manifest plus its HTTP(S) model into PackageDir. Model references may be
// absolute or relative to the final manifest URL. The URL-derived package name
// is stable, the installed manifest uses a local filename, and both files become
// visible only through atomic renames.
func InstallPackageURL(parent context.Context, manifestURL string) (string, error) {
	return InstallPackageURLRevision(parent, manifestURL, "")
}

// InstallPackageURLRevision installs a package using Tater's model revision as
// part of the cache identity. A trainer may publish new bytes at a stable JSON
// URL; without the revision, a live settings push would incorrectly retain the
// previous validated package forever.
func InstallPackageURLRevision(parent context.Context, manifestURL, revision string) (string, error) {
	parsed, err := validatedHTTPURL(manifestURL)
	if err != nil {
		return "", fmt.Errorf("microwakeword: %w", err)
	}
	digest := sha256.Sum256([]byte(parsed.String() + "\n" + strings.TrimSpace(revision)))
	packageName := "tater_custom_" + hex.EncodeToString(digest[:8])
	dir := PackageDir()
	manifestPath := filepath.Join(dir, packageName+".json")
	modelPath := filepath.Join(dir, packageName+".tflite")

	ctx, cancel := context.WithTimeout(parent, packageDownloadTimeout)
	defer cancel()
	client := packageHTTPClient(packageDownloadTimeout)
	cached := cachedPackageValid(manifestPath, modelPath)
	if cached {
		if cachedPackageExtrasValid(packageName) {
			return packageName, nil
		}
		installed, _ := ReadPackageManifest(packageName)
		if !installed.SourceBundle {
			setCompanionInstallError(packageName, installCompanion(ctx, client, parsed, packageName, nil, nil))
			return packageName, nil
		}
	}
	manifestBody, finalManifestURL, err := downloadPackageFile(ctx, client, parsed.String(), maxCompanionBundleBytes)
	if err != nil {
		if cached {
			return packageName, nil
		}
		return "", err
	}
	var format struct {
		Type string `json:"type"`
	}
	if err := json.NewDecoder(bytes.NewReader(manifestBody)).Decode(&format); err != nil {
		return "", fmt.Errorf("microwakeword: decode wake package: %w", err)
	}
	var bundle *WakeBundle
	var manifest Manifest
	var modelURL *url.URL
	publishedManifestBody := manifestBody
	if format.Type == "tater_wake_word_bundle" {
		parsedBundle, parseErr := ParseWakeBundle(manifestBody)
		if parseErr != nil {
			return "", parseErr
		}
		bundle = &parsedBundle
		manifest, err = bundleDetectorManifest(ctx, client, finalManifestURL, manifestBody, parsedBundle)
		if err != nil {
			return "", err
		}
		manifest.SourceBundle = true
		modelURL = finalManifestURL.ResolveReference(&url.URL{Path: bundle.MicroWakeWord.Model})
	} else {
		if int64(len(manifestBody)) > maxManifestBytes {
			return "", fmt.Errorf("microwakeword: wake manifest is too large")
		}
		manifest, err = decodeManifest(manifestBody)
		if err != nil {
			return "", err
		}
		modelReference, parseErr := url.Parse(manifest.Model)
		if parseErr != nil {
			return "", fmt.Errorf("microwakeword: invalid model URL: %w", parseErr)
		}
		modelURL = finalManifestURL.ResolveReference(modelReference)
	}
	if _, err := validatedHTTPURL(modelURL.String()); err != nil {
		return "", fmt.Errorf("microwakeword: model %w", err)
	}
	if err := validateModelName(path.Base(modelURL.Path)); err != nil {
		return "", err
	}
	manifest.Model = filepath.Base(modelPath)
	if err := manifest.Validate(); err != nil {
		return "", err
	}
	modelBody, _, err := downloadPackageFile(ctx, client, modelURL.String(), maxModelBytes)
	if err != nil {
		return "", err
	}
	if !isTFLite(modelBody) {
		return "", fmt.Errorf("microwakeword: downloaded model is not a TFLite FlatBuffer")
	}
	if bundle != nil && (!digestMatches(modelBody, bundle.MicroWakeWord.ModelSHA256) ||
		(bundle.MicroWakeWord.ModelSizeBytes > 0 && int64(len(modelBody)) != bundle.MicroWakeWord.ModelSizeBytes)) {
		return "", fmt.Errorf("microwakeword: wake bundle MWW model size or SHA-256 mismatch")
	}
	manifestBody, err = json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", fmt.Errorf("microwakeword: encode installed manifest: %w", err)
	}
	manifestBody = append(manifestBody, '\n')
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("microwakeword: create package directory: %w", err)
	}
	if err := atomicPackageWrite(modelPath, modelBody, 0o644); err != nil {
		return "", err
	}
	if err := atomicPackageWrite(manifestPath, manifestBody, 0o644); err != nil {
		_ = os.Remove(modelPath)
		return "", err
	}
	if bundle != nil {
		setCompanionInstallError(packageName, installCompanionArtifacts(ctx, client, finalManifestURL, packageName, *bundle))
	} else {
		setCompanionInstallError(packageName, installCompanion(ctx, client, finalManifestURL, packageName, publishedManifestBody, modelBody))
	}
	return packageName, nil
}

func bundleDetectorManifest(ctx context.Context, client *http.Client, base *url.URL, raw []byte, bundle WakeBundle) (Manifest, error) {
	micro := bundle.MicroWakeWord
	if micro.Model == "" {
		return Manifest{}, fmt.Errorf("microwakeword: wake bundle has no MWW model")
	}
	if micro.Manifest != "" {
		manifest, _, err := downloadPackageFile(ctx, client, base.ResolveReference(&url.URL{Path: micro.Manifest}).String(), maxManifestBytes)
		if err != nil {
			return Manifest{}, err
		}
		if !digestMatches(manifest, micro.ManifestSHA256) {
			return Manifest{}, fmt.Errorf("microwakeword: wake bundle manifest does not match its SHA-256")
		}
		return decodeManifest(manifest)
	}
	var embedded struct {
		Micro Manifest `json:"micro_wake_word"`
	}
	if err := json.Unmarshal(raw, &embedded); err != nil {
		return Manifest{}, err
	}
	manifest := embedded.Micro
	manifest.Type = "micro"
	manifest.WakeWord = bundle.WakeWord
	if manifest.Version == 0 {
		manifest.Version = 2
	}
	return manifest, nil
}

// InstallCompanionURLRevision installs a trainer-produced .wake-bundle.json
// without requiring its microWakeWord half to be active. This is the source
// path used when OWW is the primary detector or uses a separately selected
// model. The bundle still authenticates every OWW artifact by size and hash.
func InstallCompanionURLRevision(parent context.Context, bundleURL, revision string) (string, error) {
	parsed, err := validatedHTTPURL(bundleURL)
	if err != nil {
		return "", fmt.Errorf("microwakeword: %w", err)
	}
	digest := sha256.Sum256([]byte(parsed.String() + "\n" + strings.TrimSpace(revision)))
	packageName := "tater_oww_" + hex.EncodeToString(digest[:8])
	cached := cachedCompanionValid(packageName)
	if cached && cachedPackageExtrasValid(packageName) {
		return packageName, nil
	}
	ctx, cancel := context.WithTimeout(parent, packageDownloadTimeout)
	defer cancel()
	client := packageHTTPClient(packageDownloadTimeout)
	bundleRaw, finalBundleURL, err := downloadPackageFile(ctx, client, parsed.String(), maxCompanionBundleBytes)
	if err != nil {
		if cached {
			return packageName, nil
		}
		return "", err
	}
	bundle, err := ParseWakeBundle(bundleRaw)
	if err != nil {
		return "", err
	}
	if err := installCompanionArtifacts(ctx, client, finalBundleURL, packageName, bundle); err != nil {
		setCompanionInstallError(packageName, err)
		return "", err
	}
	setCompanionInstallError(packageName, nil)
	return packageName, nil
}

func installCompanion(ctx context.Context, client *http.Client, manifestURL *url.URL,
	packageName string, downloadedManifest, downloadedModel []byte) error {
	if manifestURL == nil {
		return fmt.Errorf("microwakeword: companion manifest URL is unavailable")
	}
	bundleURL := *manifestURL
	bundleURL.Path = strings.TrimSuffix(bundleURL.Path, filepath.Ext(bundleURL.Path)) + CompanionBundleSuffix
	bundleURL.RawPath = ""
	bundleRaw, finalBundleURL, found, err := downloadOptionalPackageFile(
		ctx, client, bundleURL.String(), maxCompanionBundleBytes)
	if err != nil || !found {
		if !found && err == nil {
			return ErrCompanionUnavailable
		}
		return err
	}
	bundle, err := ParseWakeBundle(bundleRaw)
	if err != nil {
		return err
	}
	if len(downloadedManifest) > 0 {
		if !digestMatches(downloadedManifest, bundle.MicroWakeWord.ManifestSHA256) ||
			!digestMatches(downloadedModel, bundle.MicroWakeWord.ModelSHA256) {
			return fmt.Errorf("microwakeword: companion bundle does not match its MWW package")
		}
	} else {
		installedModel, readErr := readLimited(
			filepath.Join(PackageDir(), packageName+".tflite"), maxModelBytes)
		if readErr != nil || !digestMatches(installedModel, bundle.MicroWakeWord.ModelSHA256) {
			return fmt.Errorf("microwakeword: companion bundle does not match the cached MWW model")
		}
	}
	return installCompanionArtifacts(ctx, client, finalBundleURL, packageName, bundle)
}

func installCompanionArtifacts(ctx context.Context, client *http.Client, finalBundleURL *url.URL,
	packageName string, bundle WakeBundle) error {
	var boundaryModel []byte
	if bundle.WakeBoundary.Model != "" {
		boundaryRef, err := url.Parse(bundle.WakeBoundary.Model)
		if err != nil {
			return fmt.Errorf("microwakeword: invalid wake boundary model URL: %w", err)
		}
		boundaryModel, _, err = downloadPackageFile(ctx, client,
			finalBundleURL.ResolveReference(boundaryRef).String(), maxBoundaryModelBytes)
		if err != nil {
			return err
		}
		if int64(len(boundaryModel)) != bundle.WakeBoundary.ModelSizeBytes ||
			!digestMatches(boundaryModel, bundle.WakeBoundary.ModelSHA256) {
			return fmt.Errorf("microwakeword: wake boundary model size or SHA-256 mismatch")
		}
		if len(boundaryModel) < 8 || string(boundaryModel[4:8]) != "TFL3" {
			return fmt.Errorf("microwakeword: downloaded wake boundary model is not a TFLite FlatBuffer")
		}
	}
	var metadata []byte
	if bundle.OpenWakeWord.Metadata != "" {
		metadataRef, err := url.Parse(bundle.OpenWakeWord.Metadata)
		if err != nil {
			return fmt.Errorf("microwakeword: invalid OWW metadata URL: %w", err)
		}
		metadata, _, err = downloadPackageFile(ctx, client,
			finalBundleURL.ResolveReference(metadataRef).String(), maxCompanionMetadataBytes)
		if err != nil {
			return err
		}
		if !digestMatches(metadata, bundle.OpenWakeWord.MetadataSHA256) {
			return fmt.Errorf("microwakeword: OWW metadata SHA-256 mismatch")
		}
	}
	var artifact BundleArtifact
	var model []byte
	if len(bundle.OpenWakeWord.Artifacts) > 0 {
		var err error
		artifact, err = companionONNXArtifact(bundle.OpenWakeWord.Artifacts)
		if err != nil {
			return err
		}
		modelRef, err := url.Parse(artifact.File)
		if err != nil {
			return fmt.Errorf("microwakeword: invalid OWW model URL: %w", err)
		}
		model, _, err = downloadPackageFile(ctx, client,
			finalBundleURL.ResolveReference(modelRef).String(), maxCompanionModelBytes)
		if err != nil {
			return err
		}
		if int64(len(model)) != artifact.SizeBytes || !digestMatches(model, artifact.SHA256) {
			return fmt.Errorf("microwakeword: OWW model size or SHA-256 mismatch")
		}
		if len(model) < 2 || model[0] != 0x08 {
			return fmt.Errorf("microwakeword: downloaded OWW model is not an ONNX ModelProto")
		}
	} else if len(boundaryModel) == 0 && bundle.WakeVerifier.Model == "" {
		return ErrCompanionUnavailable
	}

	dir := PackageDir()
	prefix, _ := companionPrefix(packageName)
	metadataName := ""
	if len(metadata) > 0 {
		metadataName = prefix + CompanionMetadataSuffix
	}
	modelName := ""
	if len(model) > 0 {
		modelName = prefix + CompanionONNXModelSuffix
	}
	boundaryName := ""
	if len(boundaryModel) > 0 {
		boundaryName = prefix + BoundaryTFLiteModelSuffix
		bundle.WakeBoundary.Model = boundaryName
	}
	bundleName := prefix + CompanionBundleSuffix
	if modelName != "" {
		bundle.OpenWakeWord.Metadata = metadataName
		bundle.OpenWakeWord.Artifacts = map[string]BundleArtifact{
			"onnx": {File: modelName, SHA256: artifact.SHA256, SizeBytes: int64(len(model))},
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	installRoomVerifierArtifact(ctx, client, finalBundleURL, prefix, &bundle)
	bundleBody, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return fmt.Errorf("microwakeword: encode installed wake bundle: %w", err)
	}
	bundleBody = append(bundleBody, '\n')
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("microwakeword: create package directory: %w", err)
	}
	if modelName != "" {
		if err := atomicPackageWrite(filepath.Join(dir, modelName), model, 0o644); err != nil {
			return err
		}
	}
	if boundaryName != "" {
		if err := atomicPackageWrite(filepath.Join(dir, boundaryName), boundaryModel, 0o644); err != nil {
			return err
		}
	}
	if metadataName != "" {
		if err := atomicPackageWrite(filepath.Join(dir, metadataName), metadata, 0o644); err != nil {
			return err
		}
	}
	return atomicPackageWrite(filepath.Join(dir, bundleName), bundleBody, 0o644)
}

func installRoomVerifierArtifact(ctx context.Context, client *http.Client, base *url.URL, prefix string, bundle *WakeBundle) {
	v := &bundle.WakeVerifier
	if v.Model == "" {
		return
	}
	source := base.ResolveReference(&url.URL{Path: v.Model})
	v.Model = prefix + verifierProfileSuffix
	file := filepath.Join(PackageDir(), v.Model)
	if previous, err := readVerifiedFile(file, maxVerifierProfileBytes, v.ModelSHA256); err == nil && int64(len(previous)) == v.ModelSizeBytes {
		return
	}
	data, _, err := downloadPackageFile(ctx, client, source.String(), maxVerifierProfileBytes)
	if err != nil || int64(len(data)) != v.ModelSizeBytes || !digestMatches(data, v.ModelSHA256) {
		return
	}
	if _, err = parseRoomProfile(data, bundle.MicroWakeWord.ModelSHA256); err == nil {
		// A partial download or a disk error cannot replace an active detector.
		_ = atomicPackageWrite(file, data, 0o644)
	}
}

func downloadOptionalPackageFile(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, *url.URL, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, false, fmt.Errorf("microwakeword: create companion download: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, false, fmt.Errorf("microwakeword: download %s: %w", rawURL, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil, false, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, false, fmt.Errorf("microwakeword: download %s: HTTP %d", rawURL, response.StatusCode)
	}
	finalURL, err := validatedHTTPURL(response.Request.URL.String())
	if err != nil {
		return nil, nil, false, err
	}
	if response.ContentLength > limit {
		return nil, nil, false, fmt.Errorf("microwakeword: companion download exceeds %d bytes", limit)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, nil, false, fmt.Errorf("microwakeword: read companion download: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, nil, false, fmt.Errorf("microwakeword: companion download exceeds %d bytes", limit)
	}
	return body, finalURL, true, nil
}

func digestMatches(body []byte, expected string) bool {
	digest := sha256.Sum256(body)
	return strings.EqualFold(hex.EncodeToString(digest[:]), strings.TrimSpace(expected))
}

func cachedCompanionValid(packageName string) bool {
	prefix, err := companionPrefix(packageName)
	if err != nil {
		return false
	}
	raw, err := readLimited(filepath.Join(PackageDir(), prefix+CompanionBundleSuffix), maxCompanionBundleBytes)
	if err != nil {
		return false
	}
	bundle, err := ParseWakeBundle(raw)
	if err != nil {
		return false
	}
	if bundle.WakeBoundary.Model != "" {
		if _, err = readVerifiedFile(
			filepath.Join(PackageDir(), bundle.WakeBoundary.Model),
			maxBoundaryModelBytes,
			bundle.WakeBoundary.ModelSHA256,
		); err != nil {
			return false
		}
	}
	artifact, err := companionONNXArtifact(bundle.OpenWakeWord.Artifacts)
	if err != nil {
		return false
	}
	if bundle.OpenWakeWord.Metadata != "" {
		if _, err = readVerifiedFile(
			filepath.Join(PackageDir(), bundle.OpenWakeWord.Metadata),
			maxCompanionMetadataBytes,
			bundle.OpenWakeWord.MetadataSHA256,
		); err != nil {
			return false
		}
	}
	_, err = readVerifiedFile(
		filepath.Join(PackageDir(), artifact.File),
		maxCompanionModelBytes,
		artifact.SHA256,
	)
	return err == nil
}

func cachedBoundaryValid(packageName string) bool {
	prefix, err := companionPrefix(packageName)
	if err != nil {
		return false
	}
	raw, err := readLimited(filepath.Join(PackageDir(), prefix+CompanionBundleSuffix), maxCompanionBundleBytes)
	if err != nil {
		return false
	}
	bundle, err := ParseWakeBundle(raw)
	if err != nil || bundle.WakeBoundary.Model == "" {
		return false
	}
	_, err = readVerifiedFile(
		filepath.Join(PackageDir(), bundle.WakeBoundary.Model),
		maxBoundaryModelBytes,
		bundle.WakeBoundary.ModelSHA256,
	)
	return err == nil
}

func cachedPackageExtrasValid(packageName string) bool {
	prefix, err := companionPrefix(packageName)
	if err != nil {
		return false
	}
	raw, err := readLimited(filepath.Join(PackageDir(), prefix+CompanionBundleSuffix), maxCompanionBundleBytes)
	if err != nil {
		return false
	}
	bundle, err := ParseWakeBundle(raw)
	if err != nil {
		return false
	}
	hasExtras := false
	if len(bundle.OpenWakeWord.Artifacts) > 0 {
		hasExtras = true
		if !cachedCompanionValid(packageName) {
			return false
		}
	}
	if bundle.WakeBoundary.Model != "" {
		hasExtras = true
		if !cachedBoundaryValid(packageName) {
			return false
		}
	}
	if bundle.WakeVerifier.Model != "" {
		if _, err := readRoomProfile(packageName); err != nil {
			return false
		}
		hasExtras = true
	}
	return hasExtras
}

func packageHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	tlsConfig := transport.TLSClientConfig
	if tlsConfig == nil {
		tlsConfig = &tls.Config{}
	} else {
		tlsConfig = tlsConfig.Clone()
	}
	tlsConfig.Time = clock.VerificationNow
	transport.TLSClientConfig = tlsConfig
	return &http.Client{Timeout: timeout, Transport: transport}
}

func validatedHTTPURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid package URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("package URL must use http:// or https://")
	}
	return parsed, nil
}

func downloadPackageFile(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, *url.URL, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("microwakeword: create download: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("microwakeword: download %s: %w", rawURL, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("microwakeword: download %s: HTTP %d", rawURL, response.StatusCode)
	}
	finalURL, err := validatedHTTPURL(response.Request.URL.String())
	if err != nil {
		return nil, nil, err
	}
	if response.ContentLength > limit {
		return nil, nil, fmt.Errorf("microwakeword: download exceeds %d bytes", limit)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("microwakeword: read download: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, nil, fmt.Errorf("microwakeword: download exceeds %d bytes", limit)
	}
	return body, finalURL, nil
}

func cachedPackageValid(manifestPath, modelPath string) bool {
	raw, err := readLimited(manifestPath, maxManifestBytes)
	if err != nil {
		return false
	}
	manifest, err := ParseManifest(raw)
	if err != nil || manifest.Model != filepath.Base(modelPath) {
		return false
	}
	model, err := readLimited(modelPath, maxModelBytes)
	return err == nil && len(model) >= 8 && string(model[4:8]) == "TFL3"
}

func atomicPackageWrite(path string, body []byte, mode os.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".mww-*")
	if err != nil {
		return fmt.Errorf("microwakeword: create temporary package file: %w", err)
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(body); err != nil {
		temporary.Close()
		return fmt.Errorf("microwakeword: write package file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("microwakeword: sync package file: %w", err)
	}
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return fmt.Errorf("microwakeword: chmod package file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("microwakeword: close package file: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("microwakeword: install package file: %w", err)
	}
	return nil
}
