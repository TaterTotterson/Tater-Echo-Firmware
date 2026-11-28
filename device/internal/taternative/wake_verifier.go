package taternative

import (
	"encoding/binary"
	"errors"
	"log"
	"strings"
	"time"
)

const (
	wakeVerifierVersion      = 1
	wakeVerifierCodecPCM16LE = 1
	wakeVerifierFlagEnforce  = 0x01
	wakeVerifierHeaderBytes  = 20
	wakeVerifierMinMS        = 500
	wakeVerifierMaxMS        = 2000
	wakeVerifierMaxPending   = 32
)

var wakeVerifierMagic = [4]byte{'T', 'W', 'V', '1'}

func buildWakeVerifierPacket(pcm []byte, requestID uint32, enforce bool) ([]byte, error) {
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		return nil, errors.New("wake verifier PCM must contain complete 16-bit samples")
	}
	samples := len(pcm) / 2
	if samples > SampleRate*2 {
		return nil, errors.New("wake verifier PCM exceeds two seconds")
	}
	packet := make([]byte, wakeVerifierHeaderBytes+len(pcm))
	copy(packet[:4], wakeVerifierMagic[:])
	packet[4] = wakeVerifierVersion
	packet[5] = wakeVerifierCodecPCM16LE
	flags := uint16(0)
	if enforce {
		flags = wakeVerifierFlagEnforce
	}
	binary.LittleEndian.PutUint16(packet[6:8], flags)
	binary.LittleEndian.PutUint32(packet[8:12], requestID)
	binary.LittleEndian.PutUint32(packet[12:16], SampleRate)
	binary.LittleEndian.PutUint32(packet[16:20], uint32(samples))
	copy(packet[wakeVerifierHeaderBytes:], pcm)
	return packet, nil
}

func (c *Client) wakeVerifierSettings() (windowMS, timeoutMS int) {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	windowMS = clamp(intValue(c.settings["wake_verifier_window_ms"], 1000), wakeVerifierMinMS, wakeVerifierMaxMS)
	timeoutMS = clamp(intValue(c.settings["wake_verifier_timeout_ms"], 500), 100, 2000)
	return
}

func (c *Client) wakeVerifierAudio(windowMS int) []byte {
	return c.wakeVerifierAudioWithFrames(windowMS, nil)
}

func (c *Client) wakeVerifierAudioWithFrames(windowMS int, preferredFrames [][]byte) []byte {
	requested := SampleRate * 2 * windowMS / 1000
	minimum := SampleRate * 2 * wakeVerifierMinMS / 1000
	frames := cloneFrames(preferredFrames)
	if len(frames) == 0 {
		c.audioMu.Lock()
		frames = cloneFrames(c.preRoll)
		c.audioMu.Unlock()
	}
	total := 0
	for _, frame := range frames {
		total += len(frame)
	}
	if total < minimum {
		return nil
	}
	pcm := make([]byte, 0, total)
	for _, frame := range frames {
		pcm = append(pcm, frame...)
	}
	if len(pcm) > requested {
		pcm = pcm[len(pcm)-requested:]
	}
	return pcm
}

// wakeVerifierCapturedAudio flattens an already phrase-aligned capture without
// applying the user's legacy tail-window setting. Echo array firmware selects
// this interval against the detector timestamp, so tail-trimming it here would
// recreate the callback-relative cropping this path exists to prevent.
func wakeVerifierCapturedAudio(frames [][]byte) []byte {
	minimum := SampleRate * 2 * wakeVerifierMinMS / 1000
	maximum := SampleRate * 2 * wakeVerifierMaxMS / 1000
	total := 0
	for _, frame := range frames {
		total += len(frame) - len(frame)%2
	}
	if total < minimum {
		return nil
	}
	pcm := make([]byte, 0, total)
	for _, frame := range frames {
		usable := len(frame) - len(frame)%2
		pcm = append(pcm, frame[:usable]...)
	}
	if len(pcm) > maximum {
		pcm = pcm[len(pcm)-maximum:]
	}
	return pcm
}

func (c *Client) queueWakeVerification(wakeWord string, score float32, enforce bool) bool {
	return c.queueWakeVerificationWithFrames(wakeWord, score, enforce, nil)
}

func (c *Client) queueWakeVerificationWithFrames(wakeWord string, score float32, enforce bool, preferredFrames [][]byte) bool {
	return c.queueWakeVerificationWithCapture(wakeWord, score, enforce, nil, preferredFrames)
}

func (c *Client) queueWakeVerificationWithCapture(
	wakeWord string,
	score float32,
	enforce bool,
	verifierCapture [][]byte,
	commandPreRoll [][]byte,
) bool {
	return c.queueWakeVerificationWithBoundary(
		wakeWord, score, enforce, verifierCapture, commandPreRoll, nil,
	)
}

func (c *Client) queueWakeVerificationWithBoundary(
	wakeWord string,
	score float32,
	enforce bool,
	verifierCapture [][]byte,
	wakePreRoll [][]byte,
	commandPostWake [][]byte,
	recordings ...*WakeRecording,
) bool {
	windowMS, timeoutMS := c.wakeVerifierSettings()
	anchored := len(verifierCapture) > 0 || (len(recordings) > 0 && recordings[0] != nil && recordings[0].VerificationSamples > 0)
	var recording *WakeRecording
	if len(recordings) > 0 {
		recording = recordings[0]
	}
	var pcm []byte
	if recording != nil && recording.VerificationSamples > 0 && recording.VerificationOffset >= 0 && (recording.VerificationOffset+recording.VerificationSamples)*2 <= len(recording.PCM) {
		pcm = recording.PCM[recording.VerificationOffset*2 : (recording.VerificationOffset+recording.VerificationSamples)*2]
	} else {
		pcm = wakeVerifierCapturedAudio(verifierCapture)
	}
	if !anchored {
		pcm = c.wakeVerifierAudioWithFrames(windowMS, wakePreRoll)
	}
	if len(pcm) == 0 {
		log.Printf("[tater-native] wake verification skipped: capture ring not ready")
		if enforce {
			return c.startWakeWithBufferedAudio(wakeWord, score, wakePreRoll, commandPostWake)
		}
		return false
	}

	c.verifyMu.Lock()
	if enforce {
		for _, pending := range c.verifyRequests {
			if pending.enforce {
				c.verifyMu.Unlock()
				return false
			}
		}
	}
	c.verifyNext++
	if c.verifyNext == 0 {
		c.verifyNext = 1
	}
	requestID := c.verifyNext
	if len(c.verifyRequests) >= wakeVerifierMaxPending {
		for id, pending := range c.verifyRequests {
			if !pending.enforce {
				if pending.timer != nil {
					pending.timer.Stop()
				}
				delete(c.verifyRequests, id)
				break
			}
		}
	}
	pending := &wakeVerification{
		enforce: enforce, wakeWord: wakeWord, score: score,
		preRoll:  cloneTailFrames(wakePreRoll, preRollChunks),
		postWake: cloneTailFrames(commandPostWake, preRollChunks),
	}
	c.verifyRequests[requestID] = pending
	c.verifyLastReason = "pending"
	if enforce {
		pending.timer = time.AfterFunc(time.Duration(timeoutMS)*time.Millisecond, func() {
			c.completeWakeVerification(requestID, true, false, "satellite_timeout_fail_open")
		})
	}
	c.verifyMu.Unlock()
	if enforce {
		c.audioMu.Lock()
		c.verifyCaptureActive = true
		c.verifyPostRoll = make([][]byte, 0, preRollChunks)
		c.audioMu.Unlock()
	}

	flags := uint16(2)
	if enforce {
		flags |= 1
	}
	c.stateMu.RLock()
	capture := boolValue(c.settings["capture_wake_audio"])
	c.stateMu.RUnlock()
	if capture {
		flags |= 4
	}
	streamed := c.queueWakeRecording(recording, requestID, flags, wakeWord, score)
	var err error
	sent := streamed
	if !streamed {
		var packet []byte
		packet, err = buildWakeVerifierPacket(pcm, requestID, enforce)
		sent = err == nil && c.sendBinary(packet)
	}
	if err != nil || !sent {
		return c.completeWakeVerification(requestID, true, false, "queue_fail_open")
	}
	mode := "observe"
	if enforce {
		mode = "enforce"
	}
	log.Printf("[tater-native] wake verification queued request=%d mode=%s samples=%d anchored=%t", requestID, mode, len(pcm)/2, anchored)
	return true
}

func (c *Client) handleWakeVerificationResult(payload map[string]any) {
	requestID := uint32(intValue(payload["request_id"], 0))
	if requestID == 0 {
		return
	}
	available := true
	if _, present := payload["available"]; present {
		available = boolValue(payload["available"])
	}
	c.completeWakeVerification(requestID, boolValue(payload["accepted"]), available, stringValue(payload["reason"]))
}

func (c *Client) completeWakeVerification(requestID uint32, accepted, available bool, reason string) bool {
	c.verifyMu.Lock()
	pending := c.verifyRequests[requestID]
	if pending == nil {
		c.verifyMu.Unlock()
		return false
	}
	delete(c.verifyRequests, requestID)
	if pending.timer != nil {
		pending.timer.Stop()
	}
	c.verifyCompleted++
	failOpen := !available
	if !accepted && !failOpen {
		c.verifyRejections++
	}
	if failOpen {
		c.verifyFailOpen++
	}
	if strings.TrimSpace(reason) == "" {
		if accepted {
			reason = "accepted"
		} else {
			reason = "rejected"
		}
	}
	c.verifyLastReason = reason
	c.verifyMu.Unlock()

	log.Printf("[tater-native] wake verification result request=%d accepted=%t available=%t enforced=%t reason=%s", requestID, accepted, available, pending.enforce, reason)
	if pending.enforce && (accepted || failOpen) {
		// Playback can begin while the verifier is processing the captured
		// phrase. Reapply the barge-in gate at the last possible moment so a
		// stale acceptance cannot cancel the satellite's own reply. The capture
		// stays active until startVoice atomically hands it to pendingAudio, so
		// speech cannot disappear in the verifier-to-turn transition.
		return c.startWakeWithVerifierCapture(pending.wakeWord, pending.score, pending.preRoll, pending.postWake)
	}
	if pending.enforce {
		c.clearVerifierCapture()
	}
	return false
}

func (c *Client) clearVerifierCapture() {
	c.audioMu.Lock()
	c.verifyPostRoll = nil
	c.verifyCaptureActive = false
	c.audioMu.Unlock()
}

// cancelWakeVerificationsForPlayback invalidates candidates captured before a
// protected reply began. With barge-in enabled they remain valid; otherwise a
// late verifier result must not be able to interrupt that reply.
func (c *Client) cancelWakeVerificationsForPlayback() {
	c.stateMu.RLock()
	bargeIn := boolValue(c.settings["barge_in_enabled"])
	c.stateMu.RUnlock()
	if bargeIn {
		return
	}

	c.verifyMu.Lock()
	cancelled := 0
	for id, pending := range c.verifyRequests {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(c.verifyRequests, id)
		cancelled++
	}
	if cancelled > 0 {
		c.verifyLastReason = "reply_playback_suppressed"
	}
	c.verifyMu.Unlock()
	c.clearVerifierCapture()
	if cancelled > 0 {
		log.Printf("[tater-native] cancelled %d pending wake verification(s): protected reply playback started", cancelled)
	}
}

func (c *Client) cancelWakeVerifications() {
	c.verifyMu.Lock()
	for id, pending := range c.verifyRequests {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(c.verifyRequests, id)
	}
	c.verifyMu.Unlock()
	c.clearVerifierCapture()
}

func (c *Client) wakeVerifierStatus() map[string]any {
	c.verifyMu.Lock()
	defer c.verifyMu.Unlock()
	pendingID := uint32(0)
	for id, pending := range c.verifyRequests {
		if pending.enforce {
			pendingID = id
			break
		}
	}
	return map[string]any{
		"pending": pendingID != 0, "pending_id": pendingID,
		"completed": c.verifyCompleted, "rejections": c.verifyRejections,
		"fail_open": c.verifyFailOpen, "last_reason": c.verifyLastReason,
	}
}

// WakeVerifierStatus exposes a snapshot for the firmware heartbeat while the
// internal helper remains shared with the client's own top-level diagnostics.
func (c *Client) WakeVerifierStatus() map[string]any { return c.wakeVerifierStatus() }
