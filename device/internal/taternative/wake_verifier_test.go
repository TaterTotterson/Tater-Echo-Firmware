package taternative

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestBuildWakeVerifierPacket(t *testing.T) {
	pcm := []byte{1, 0, 2, 0}
	packet, err := buildWakeVerifierPacket(pcm, 0x12345678, true)
	if err != nil {
		t.Fatal(err)
	}
	if string(packet[:4]) != "TWV1" || packet[4] != 1 || packet[5] != 1 {
		t.Fatalf("invalid verifier prefix: %v", packet[:6])
	}
	if flags := binary.LittleEndian.Uint16(packet[6:8]); flags != wakeVerifierFlagEnforce {
		t.Fatalf("flags = %d", flags)
	}
	if id := binary.LittleEndian.Uint32(packet[8:12]); id != 0x12345678 {
		t.Fatalf("request id = %#x", id)
	}
	if rate := binary.LittleEndian.Uint32(packet[12:16]); rate != SampleRate {
		t.Fatalf("sample rate = %d", rate)
	}
	if samples := binary.LittleEndian.Uint32(packet[16:20]); samples != 2 {
		t.Fatalf("samples = %d", samples)
	}
	if got := packet[wakeVerifierHeaderBytes:]; string(got) != string(pcm) {
		t.Fatalf("PCM = %v, want %v", got, pcm)
	}
}

func TestEnforcedWakeVerifierRejectsThenAccepts(t *testing.T) {
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "enforce"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.stateMu.Unlock()
	c.PushAudio(make([]byte, SampleRate)) // 500 ms of S16 mono PCM

	if !c.Wake("hey_tater", 0.98) {
		t.Fatal("enforced wake was not queued")
	}
	first := <-c.out
	if first.kind != websocket.BinaryMessage || string(first.data[:4]) != "TWV1" {
		t.Fatalf("first frame is not wake verification: kind=%d", first.kind)
	}
	firstID := binary.LittleEndian.Uint32(first.data[8:12])
	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(firstID), "accepted": false, "available": true, "reason": "no_phrase",
	})
	select {
	case frame := <-c.out:
		t.Fatalf("rejected verification opened a turn: kind=%d data=%q", frame.kind, frame.data)
	case <-time.After(25 * time.Millisecond):
	}

	if !c.Wake("hey_tater", 0.99) {
		t.Fatal("second enforced wake was not queued")
	}
	second := <-c.out
	secondID := binary.LittleEndian.Uint32(second.data[8:12])
	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(secondID), "accepted": true, "available": true, "reason": "phrase_match",
	})
	started := <-c.out
	if started.kind != websocket.TextMessage {
		t.Fatalf("accepted wake frame kind = %d", started.kind)
	}
	var message Envelope
	if err := json.Unmarshal(started.data, &message); err != nil {
		t.Fatal(err)
	}
	if message.Type != "voice.start" || message.Payload["source"] != "local_wake" {
		t.Fatalf("accepted wake message = %#v", message)
	}
	status := c.wakeVerifierStatus()
	if status["completed"] != uint64(2) || status["rejections"] != uint64(1) {
		t.Fatalf("verifier status = %#v", status)
	}
}

func TestWakeHonorsBargeInSetting(t *testing.T) {
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.state = "speaking"
	c.settings["barge_in_enabled"] = false
	c.stateMu.Unlock()
	if c.Wake("hey_tater", 0.99) {
		t.Fatal("wake interrupted speech while barge-in was disabled")
	}
	c.stateMu.Lock()
	c.settings["barge_in_enabled"] = true
	c.stateMu.Unlock()
	if !c.Wake("hey_tater", 0.99) {
		t.Fatal("wake did not interrupt speech while barge-in was enabled")
	}
}

func TestWakeBlocksEveryProtectedReplyMode(t *testing.T) {
	tests := map[string]func(*Client){
		"tool narration state": func(c *Client) {
			c.stateMu.Lock()
			c.state = "tool_call"
			c.stateMu.Unlock()
		},
		"queued voice reply": func(c *Client) {
			c.playMu.Lock()
			c.voiceResponseQueued = true
			c.playMu.Unlock()
		},
		"active voice reply": func(c *Client) {
			c.playMu.Lock()
			c.voiceResponsePending = true
			c.playMu.Unlock()
		},
		"audio overlay": func(c *Client) {
			c.playMu.Lock()
			c.overlayID = "overlay-test"
			c.playMu.Unlock()
		},
		"audio scene": func(c *Client) {
			c.playMu.Lock()
			c.sceneID = "scene-test"
			c.playMu.Unlock()
		},
	}

	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.connected.Store(true)
			c.stateMu.Lock()
			c.settings["barge_in_enabled"] = false
			c.stateMu.Unlock()
			arrange(c)

			if c.Wake("hey_tater", 0.99) {
				t.Fatalf("wake interrupted %s while barge-in was disabled", name)
			}
		})
	}
}

func TestReplyPlaybackInvalidatesPendingWakeVerification(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{
		PlayVoice: func(ctx context.Context, _ PlayRequest) error {
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer close(release)
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "enforce"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.settings["barge_in_enabled"] = false
	c.stateMu.Unlock()
	c.PushAudio(make([]byte, SampleRate))

	if !c.Wake("hey_tater", 0.99) {
		t.Fatal("wake verification was not queued")
	}
	frame := <-c.out
	requestID := binary.LittleEndian.Uint32(frame.data[8:12])
	if !c.queueVoice(PlayRequest{URL: "https://audio.test/reply.wav", TTSKind: "tool"}) {
		t.Fatal("reply was not queued")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("reply did not start")
	}

	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(requestID), "accepted": true, "available": true, "reason": "phrase_match",
	})
	select {
	case outgoing := <-c.out:
		t.Fatalf("stale verification opened a turn during reply playback: kind=%d data=%q", outgoing.kind, outgoing.data)
	case <-time.After(25 * time.Millisecond):
	}
	status := c.wakeVerifierStatus()
	if status["pending"] != false || status["last_reason"] != "reply_playback_suppressed" {
		t.Fatalf("verifier status = %#v", status)
	}
}

func TestWakeVerificationRechecksBargeInBeforeStartingTurn(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{
		PlayVoice: func(ctx context.Context, _ PlayRequest) error {
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer close(release)
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "enforce"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.settings["barge_in_enabled"] = true
	c.stateMu.Unlock()
	if !c.queueVoice(PlayRequest{URL: "https://audio.test/reply.wav"}) {
		t.Fatal("reply was not queued")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("reply did not start")
	}
	c.PushAudio(make([]byte, SampleRate))
	if !c.Wake("hey_tater", 0.99) {
		t.Fatal("barge-in verification was not queued")
	}
	frame := <-c.out
	requestID := binary.LittleEndian.Uint32(frame.data[8:12])

	// Model a live setting change, or equivalently a candidate that was
	// already in flight when protected playback began.
	c.stateMu.Lock()
	c.settings["barge_in_enabled"] = false
	c.stateMu.Unlock()
	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(requestID), "accepted": true, "available": true, "reason": "phrase_match",
	})
	select {
	case outgoing := <-c.out:
		t.Fatalf("verification bypassed the final playback gate: kind=%d data=%q", outgoing.kind, outgoing.data)
	case <-time.After(25 * time.Millisecond):
	}
}

func TestTVNearbyRespectsDisabledWakeVerification(t *testing.T) {
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "off"
	c.settings["wake_environment"] = "tv_nearby"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.stateMu.Unlock()
	c.PushAudio(make([]byte, SampleRate))

	if !c.Wake("hey_tater", 0.98) {
		t.Fatal("TV-nearby wake did not start listening")
	}
	frame := <-c.out
	if frame.kind != websocket.TextMessage {
		t.Fatalf("TV-nearby wake sent verification audio with STT disabled: kind=%d", frame.kind)
	}
	var message Envelope
	if err := json.Unmarshal(frame.data, &message); err != nil || message.Type != "voice.start" {
		t.Fatalf("TV-nearby wake should send voice.start, got %q (error %v)", frame.data, err)
	}
}

func TestWakeVerifierUsesWinningBeamInsteadOfSharedMono(t *testing.T) {
	var c *Client
	captureDuringHandoff := make([]byte, 2560)
	for index := range captureDuringHandoff {
		captureDuringHandoff[index] = 0x45
	}
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{
		PlayWakeSound: func() bool {
			// This runs after verification completes but before startVoice takes
			// ownership of the buffered audio. The frame must survive that handoff.
			c.PushAudio(captureDuringHandoff)
			return true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "enforce"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.stateMu.Unlock()
	c.PushAudio(make([]byte, SampleRate))

	winning := make([][]byte, 7)
	for index := range winning {
		winning[index] = make([]byte, 2560) // one 80ms 16kHz mono S16 frame
		for byteIndex := range winning[index] {
			winning[index][byteIndex] = 0x5a
		}
	}
	agreementAudio := make([]byte, 2560)
	for index := range agreementAudio {
		agreementAudio[index] = 0x43
	}
	if !c.WakeWithBoundaryCapture("hey_tater", 0.99, winning, [][]byte{agreementAudio}, nil) {
		t.Fatal("winning-beam wake was not queued")
	}
	frame := <-c.out
	if frame.kind != websocket.BinaryMessage || string(frame.data[:4]) != "TWV1" {
		t.Fatalf("first frame is not wake verification: kind=%d", frame.kind)
	}
	pcm := frame.data[wakeVerifierHeaderBytes:]
	if len(pcm) != SampleRate || pcm[0] != 0x5a || pcm[len(pcm)-1] != 0x5a {
		t.Fatalf("verifier did not receive winning beam: bytes=%d first=%#x last=%#x", len(pcm), pcm[0], pcm[len(pcm)-1])
	}
	requestID := binary.LittleEndian.Uint32(frame.data[8:12])
	postWake := make([]byte, 2560)
	for index := range postWake {
		postWake[index] = 0x44
	}
	c.PushAudio(postWake) // command begins while STT verifies
	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(requestID), "accepted": true, "available": true, "reason": "phrase_match",
	})
	start := <-c.out
	if start.kind != websocket.TextMessage {
		t.Fatalf("accepted verifier did not start voice: kind=%d", start.kind)
	}
	c.handleVoiceStartAck(map[string]any{"ok": true})
	for index := range winning {
		preRoll := <-c.out
		if preRoll.kind != websocket.BinaryMessage || preRoll.data[0] != 0x5a {
			t.Fatalf("verified STT pre-roll frame %d lost winning beam: kind=%d first=%#x", index, preRoll.kind, preRoll.data[0])
		}
	}
	boundary := <-c.out
	if boundary.kind != websocket.TextMessage {
		t.Fatalf("verified wake boundary kind = %d", boundary.kind)
	}
	var boundaryMessage Envelope
	if err := json.Unmarshal(boundary.data, &boundaryMessage); err != nil {
		t.Fatal(err)
	}
	if boundaryMessage.Type != "voice.audio_boundary" || boundaryMessage.Payload["kind"] != "wake_preroll_end" {
		t.Fatalf("verified wake boundary = %#v", boundaryMessage)
	}
	agreementCommand := <-c.out
	if agreementCommand.kind != websocket.BinaryMessage || agreementCommand.data[0] != 0x43 {
		t.Fatalf("speech captured during wake agreement was not sent after the boundary: kind=%d first=%#x", agreementCommand.kind, agreementCommand.data[0])
	}
	verifierCommand := <-c.out
	if verifierCommand.kind != websocket.BinaryMessage || verifierCommand.data[0] != 0x44 {
		t.Fatalf("speech captured during verification was not sent after the boundary: kind=%d first=%#x", verifierCommand.kind, verifierCommand.data[0])
	}
	handoffAudio := <-c.out
	if handoffAudio.kind != websocket.BinaryMessage || handoffAudio.data[0] != 0x45 {
		t.Fatalf("speech captured during verifier handoff was lost: kind=%d first=%#x", handoffAudio.kind, handoffAudio.data[0])
	}
}

func TestWakeVerifierUsesFullAnchoredCaptureAndSeparateCommandPreRoll(t *testing.T) {
	c, err := New(Config{URL: "ws://tater.test", DeviceID: "echo-test"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_verifier_mode"] = "enforce"
	c.settings["wake_verifier_window_ms"] = 500
	c.settings["wake_verifier_timeout_ms"] = 2000
	c.stateMu.Unlock()

	command := make([][]byte, preRollChunks)
	verifier := make([][]byte, preRollChunks)
	for index := 0; index < preRollChunks; index++ {
		command[index] = make([]byte, 2560)
		verifier[index] = make([]byte, 2560)
		for byteIndex := range command[index] {
			command[index][byteIndex] = 0x33
			verifier[index][byteIndex] = 0x6a
		}
	}

	if !c.WakeWithCapture("hey_tater", 0.99, command, verifier) {
		t.Fatal("captured wake was not queued")
	}
	frame := <-c.out
	if frame.kind != websocket.BinaryMessage || string(frame.data[:4]) != "TWV1" {
		t.Fatalf("first frame is not wake verification: kind=%d", frame.kind)
	}
	pcm := frame.data[wakeVerifierHeaderBytes:]
	if len(pcm) != SampleRate*2*wakeVerifierMaxMS/1000 {
		t.Fatalf("anchored verifier bytes = %d, want full two seconds", len(pcm))
	}
	if pcm[0] != 0x6a || pcm[len(pcm)-1] != 0x6a {
		t.Fatal("verifier did not receive the anchored acoustic capture")
	}

	requestID := binary.LittleEndian.Uint32(frame.data[8:12])
	c.handleWakeVerificationResult(map[string]any{
		"request_id": int(requestID), "accepted": true, "available": true, "reason": "phrase_match",
	})
	start := <-c.out
	if start.kind != websocket.TextMessage {
		t.Fatalf("accepted verifier did not start voice: kind=%d", start.kind)
	}
	c.handleVoiceStartAck(map[string]any{"ok": true})
	firstAudio := <-c.out
	if firstAudio.kind != websocket.BinaryMessage || firstAudio.data[0] != 0x33 {
		t.Fatalf("command STT did not retain its independent pre-roll: kind=%d first=%#x", firstAudio.kind, firstAudio.data[0])
	}
}
