// SPDX-License-Identifier: AGPL-3.0-only

package microwakeword

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const RoomVerifierSamples = 24000
const maxVerifierProfileBytes = 32 * 1024
const verifierProfileSuffix = ".verifier.json"
const roomAcousticSHA = "0a0073b52e073fc6791cea572c73fe6bf7e84c450153682ce800fddf277660cc"

var ErrRoomVerifierUnavailable = errors.New("microwakeword: on-device verifier profile is not included")

// These shared acoustic weights are identical to the SAT1 and Voice PE
// verifier weights. A bundle supplies the phrase-specific decoder only.
//
//go:embed models/acoustic.tflite
var roomAcoustic []byte

//go:embed models/adapter.bin
var roomAdapter []byte

type roomProfile struct {
	Type           string `json:"type"`
	Version        int    `json:"version"`
	AcousticSHA256 string `json:"acoustic_sha256"`
	DetectorSHA256 string `json:"detector_sha256"`
	SampleRate     int    `json:"sample_rate"`
	WindowSamples  int    `json:"window_samples"`
	Policy         struct {
		Environment string  `json:"environment"`
		Threshold   float64 `json:"threshold"`
		Window      int     `json:"sliding_window"`
	} `json:"detector_policy"`
	Threshold *float64    `json:"threshold"`
	Bias      *float64    `json:"score_bias"`
	Weights   []float64   `json:"score_weights"`
	Groups    []roomGroup `json:"decoder"`
}

type roomGroup struct {
	MarginMode string    `json:"margin_mode"`
	StartMin   *int      `json:"start_min"`
	StartMax   *int      `json:"start_max"`
	EndMin     int       `json:"end_min"`
	EndMax     int       `json:"end_max"`
	MinFrames  int       `json:"min_frames"`
	MaxFrames  int       `json:"max_frames"`
	Target     [][]int   `json:"target"`
	Rivals     [][][]int `json:"rivals"`
}

func parseRoomProfile(data []byte, detectorSHA string) (roomProfile, error) {
	var profile roomProfile
	if len(data) > maxVerifierProfileBytes {
		return profile, errors.New("microwakeword: verifier profile is too large")
	}
	if err := json.Unmarshal(data, &profile); err != nil {
		return profile, fmt.Errorf("microwakeword: decode verifier profile: %w", err)
	}
	if profile.Type != "phone_path_verifier" || profile.Version != 1 ||
		profile.AcousticSHA256 != roomAcousticSHA || validateSHA256(detectorSHA) != nil ||
		!strings.EqualFold(detectorSHA, profile.DetectorSHA256) ||
		profile.SampleRate != SupportedSampleRate || profile.WindowSamples != RoomVerifierSamples ||
		profile.Policy.Environment != "balanced" || profile.Policy.Window < 1 || profile.Policy.Window > 10 ||
		profile.Policy.Threshold < .01 || profile.Policy.Threshold > 1 ||
		profile.Threshold == nil || *profile.Threshold < -200000 || *profile.Threshold > 200000 ||
		profile.Bias == nil || *profile.Bias < -10000 || *profile.Bias > 10000 ||
		len(profile.Groups) < 1 || len(profile.Groups) > 2 {
		return profile, errors.New("microwakeword: invalid verifier profile or detector match")
	}
	features := 0
	for _, group := range profile.Groups {
		if !group.valid() {
			return profile, errors.New("microwakeword: invalid verifier decoder group")
		}
		features += 5 + len(group.Rivals)
	}
	if len(profile.Weights) != features {
		return profile, errors.New("microwakeword: invalid verifier score weight count")
	}
	for _, weight := range profile.Weights {
		if weight < -10000 || weight > 10000 {
			return profile, errors.New("microwakeword: invalid verifier score weight")
		}
	}
	return profile, nil
}

func (g roomGroup) valid() bool {
	if g.MarginMode != "sat1" || g.StartMin == nil || g.StartMax == nil ||
		*g.StartMin < 0 || *g.StartMax < *g.StartMin || *g.StartMax >= 50 ||
		g.EndMin < 35 || g.EndMax < g.EndMin || g.EndMax > 50 ||
		g.MinFrames < 1 || g.MaxFrames < g.MinFrames || g.MaxFrames > 50 ||
		g.EndMax < *g.StartMin+g.MinFrames || g.EndMin > *g.StartMax+g.MaxFrames ||
		len(g.Rivals) < 1 || len(g.Rivals) > 9 {
		return false
	}
	for _, phrase := range g.phrases() {
		if len(phrase) < 1 || len(phrase) > 3 {
			return false
		}
		for _, path := range phrase {
			if len(path) < 1 || len(path) > 44 || len(path) > g.MaxFrames {
				return false
			}
			for _, phone := range path {
				if phone < 0 || phone >= 41 {
					return false
				}
			}
		}
	}
	return true
}

func (g roomGroup) phrases() [][][]int { return append([][][]int{g.Target}, g.Rivals...) }

type roomScorer interface {
	Score([]int16) (float64, bool)
	Close()
}

// RoomVerifier owns one native scorer for the active phrase. Its counters
// follow the native-satellite status contract and survive model switches.
type RoomVerifier struct {
	mu        sync.Mutex
	scorer    roomScorer
	threshold float64
	arena     int
}

type RoomVerifierStats struct {
	mu                                    sync.Mutex
	observed, rejected, skipped, failures uint64
	lastScore                             float64
	lastTime                              time.Duration
}

func readRoomProfile(packageName string) (roomProfile, error) {
	prefix, err := companionPrefix(packageName)
	if err != nil {
		return roomProfile{}, err
	}
	raw, err := readLimited(filepath.Join(PackageDir(), prefix+CompanionBundleSuffix), maxCompanionBundleBytes)
	if errors.Is(err, os.ErrNotExist) {
		return roomProfile{}, ErrRoomVerifierUnavailable
	}
	if err != nil {
		return roomProfile{}, err
	}
	bundle, err := ParseWakeBundle(raw)
	if err != nil {
		return roomProfile{}, err
	}
	v := bundle.WakeVerifier
	if v.Model == "" {
		return roomProfile{}, ErrRoomVerifierUnavailable
	}
	// The standalone OWW/NWW caches contain the bundle and companion only.
	// When this cache also has an installed MWW detector, check its bytes.
	manifest, err := ReadPackageManifest(packageName)
	if err == nil {
		if _, err := readVerifiedFile(filepath.Join(PackageDir(), manifest.Model), maxModelBytes, v.DetectorSHA256); err != nil {
			return roomProfile{}, fmt.Errorf("microwakeword: verifier does not match the installed detector: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return roomProfile{}, err
	}
	data, err := readVerifiedFile(filepath.Join(PackageDir(), v.Model), maxVerifierProfileBytes, v.ModelSHA256)
	if err != nil {
		return roomProfile{}, err
	}
	if int64(len(data)) != v.ModelSizeBytes {
		return roomProfile{}, errors.New("microwakeword: verifier profile size mismatch")
	}
	return parseRoomProfile(data, bundle.MicroWakeWord.ModelSHA256)
}

func RoomVerifierProfileReady(packageName string) bool {
	_, err := readRoomProfile(packageName)
	return err == nil
}

func OpenRoomVerifier(packageName string) (*RoomVerifier, error) {
	profile, err := readRoomProfile(packageName)
	if err != nil {
		return nil, err
	}
	runtime, err := OpenNativeRuntime(filepath.Join(PackageDir(), RuntimeFilename))
	if err != nil {
		return nil, err
	}
	scorer, arena, err := runtime.newRoomScorer(profile)
	if err != nil {
		return nil, err
	}
	return &RoomVerifier{scorer: scorer, threshold: *profile.Threshold, arena: arena}, nil
}

func (v *RoomVerifier) Allows(pcm []int16, stats *RoomVerifierStats) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	start := time.Now()
	if len(pcm) != RoomVerifierSamples || v.scorer == nil {
		stats.mu.Lock()
		stats.skipped++
		stats.mu.Unlock()
		return true
	}
	score, ok := v.scorer.Score(pcm)
	stats.mu.Lock()
	defer stats.mu.Unlock()
	if !ok {
		stats.failures++
		return true
	}
	stats.observed++
	stats.lastScore = score
	stats.lastTime = time.Since(start)
	if score < v.threshold {
		stats.rejected++
		return false
	}
	return true
}

func (v *RoomVerifier) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.scorer != nil {
		v.scorer.Close()
		v.scorer = nil
	}
}

func (s *RoomVerifierStats) Status(v *RoomVerifier) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := map[string]any{
		"mode": "off", "ready": false, "observed": s.observed,
		"would_reject": s.rejected, "skipped": s.skipped, "failures": s.failures,
	}
	if v != nil {
		status["mode"] = "enforce"
		status["ready"] = true
		status["threshold"] = v.threshold
		status["arena_bytes"] = v.arena
		if s.observed > 0 {
			status["last_score"] = s.lastScore
			status["last_ms"] = s.lastTime.Milliseconds()
		}
	}
	return status
}
