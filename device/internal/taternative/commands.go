package taternative

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"
)

func (c *Client) handle(message Envelope) {
	payload := message.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	if c.timers.Handle(message.Type, message.ID, payload) {
		return
	}
	switch message.Type {
	case "identity.set":
		c.updateIdentity(message.ID, payload)
	case "sat_chat.directory":
		participants := decodeSatChatParticipants(payload["participants"])
		if hook := c.hooks.SatChatDirectory; hook != nil {
			hook(participants)
		}
	case "sat_chat.started":
		state := decodeSatChatState(payload)
		if c.stopCameraStream() {
			c.sendJSON("camera.stream.ended", "", map[string]any{
				"ok":     false,
				"reason": "sat_chat",
				"error":  "camera stream was preempted by Sat Chat",
			})
		}
		c.StopCapture(true)
		c.stopVoice()
		c.setSatChatActive(true)
		if hook := c.hooks.SatChatState; hook != nil {
			hook(state)
		}
	case "sat_chat.ended":
		c.setSatChatActive(false)
		if hook := c.hooks.SatChatState; hook != nil {
			hook(decodeSatChatState(payload))
		}
	case "display.weather":
		if hook := c.hooks.DisplayWeather; hook != nil {
			hook(copyMap(payload))
		}
	case "display.climate":
		if hook := c.hooks.DisplayClimate; hook != nil {
			hook(copyMap(payload))
		}
	case "display.cameras":
		if hook := c.hooks.DisplayCameras; hook != nil {
			hook(decodeDisplayCameras(payload))
		}
	case "display.conversation":
		if hook := c.hooks.DisplayConversation; hook != nil {
			hook(copyMap(payload))
		}
	case "display.video":
		if hook := c.hooks.DisplayVideo; hook != nil {
			hook(decodeDisplayVideo(payload))
		}
	case "display.notification":
		if hook := c.hooks.DisplayNotification; hook != nil {
			hook(copyMap(payload))
		}
	case "display.last_event":
		if hook := c.hooks.DisplayLastEvent; hook != nil {
			hook(copyMap(payload))
		}
	case "camera.snapshot":
		go c.captureCameraSnapshot(message.ID)
	case "camera.stream.start":
		c.startCameraStream(message.ID, stringValue(payload["profile"]))
	case "camera.stream.stop":
		c.stopCameraStream()
		c.sendJSON("camera.stream.stop.result", "", map[string]any{
			"reply_to": message.ID,
			"ok":       true,
		})
	case "ble.gatt":
		c.handleBLEGATT(message.ID, payload)
	case "settings":
		c.wakeTransferBusy.Add(1)
		defer c.wakeTransferBusy.Add(-1)
		c.settingsApplyMu.Lock()
		defer c.settingsApplyMu.Unlock()
		applied := payload
		result := map[string]any{"ok": true}
		accepted := true
		if hook := c.hooks.Settings; hook != nil {
			var err error
			applied, err = hook(payload)
			if err != nil {
				accepted = false
				result["ok"] = false
				result["error"] = err.Error()
			}
		}
		c.stateMu.Lock()
		if accepted {
			for key, value := range applied {
				c.settings[key] = value
			}
		}
		c.stateMu.Unlock()
		c.syncDNDState()
		if accepted {
			result["settings_generation"] = c.settingsGeneration.Add(1)
		} else {
			result["settings_generation"] = c.settingsGeneration.Load()
		}
		result["settings"] = applied
		c.sendJSON("settings.changed", message.ID, result)
	case "state":
		c.setState(stringValue(payload["state"]), payload)
	case "voice.start.ack":
		c.handleVoiceStartAck(payload)
	case "wake.capture.result":
		c.trainerMu.Lock()
		if boolValue(payload["ok"]) {
			c.trainerUploads++
			c.trainerLastError = ""
		} else {
			c.trainerUploadFailures++
			c.trainerLastError = stringValue(payload["reason"])
		}
		c.trainerMu.Unlock()
	case "wake.verify.result":
		c.handleWakeVerificationResult(payload)
	case "voice.event":
		event := strings.ToUpper(stringValue(payload["event"]))
		statePayload := voiceEventStatePayload(payload, event)
		switch event {
		case "STT_VAD_END", "STT_END":
			c.stopVoiceCapture()
			c.setState("thinking", statePayload)
		case "INTENT_START":
			c.setState("thinking", statePayload)
		case "INTENT_END":
			data, _ := payload["data"].(map[string]any)
			c.setPendingReopen(
				boolValue(data["continue_conversation"]),
				stringValue(data["conversation_id"]),
			)
			c.setState("thinking", statePayload)
		case "TOOL_CALL_START":
			c.setState("tool_call", statePayload)
		case "TTS_START", "TTS_END":
			if toolVisualPayload(statePayload) {
				c.setState("tool_call", statePayload)
			} else {
				c.setState("speaking", statePayload)
			}
		case "RUN_END":
			// playback.finished completes the old run just before a continued
			// voice.start opens the next one. A late RUN_END from that old run
			// must not close the newly pending/active microphone or clear its DOA
			// listening animation.
			if c.voiceCaptureInProgress() {
				break
			}
			c.stopVoiceCapture()
			if !c.playbackTurnInProgress() {
				c.setPendingReopen(false, "")
				c.setState("idle", payload)
			}
		case "ERROR":
			c.stopVoiceCapture()
			c.setPendingReopen(false, "")
			c.setState("error", statePayload)
		}
	case "play.url":
		if c.rejectDNDPlayback("playback.finished", message.ID, nil) {
			return
		}
		req := PlayRequest{
			URL: stringValue(payload["url"]), TTSKind: stringValue(payload["tts_kind"]),
			StateAfter:           stringValue(payload["state_after"]),
			ContinueConversation: boolValue(payload["continue_conversation"]),
			ConversationID:       stringValue(payload["conversation_id"]),
		}
		if pending, conversationID := c.pendingReopenSnapshot(); pending {
			req.ContinueConversation = true
			if req.ConversationID == "" {
				req.ConversationID = conversationID
			}
		}
		if body, ok := payload["ducking"].(map[string]any); ok {
			req.Ducking = copyMap(body)
		}
		if req.URL == "" {
			c.sendJSON("playback.finished", message.ID, map[string]any{"ok": false, "error": "url is required"})
			return
		}
		if !c.queueVoice(req) {
			c.sendJSON("playback.finished", message.ID, map[string]any{"ok": false, "error": "voice playback queue full"})
		}
	case "play.stop":
		c.stopOverlay(true)
		c.stopScene(true)
		c.stopVoice()
		c.stopVoiceCapture()
		c.setState("idle", payload)
	case "play.tone":
		if c.rejectDNDPlayback("playback.finished", message.ID, nil) {
			return
		}
		// Tone URLs use the same player when provided; otherwise acknowledge
		// without inventing a built-in asset that the Echo image may not have.
		if url := stringValue(payload["url"]); url != "" {
			if !c.queueVoice(PlayRequest{URL: url, TTSKind: "tone"}) {
				c.sendJSON("playback.finished", message.ID, map[string]any{"ok": false, "error": "voice playback queue full"})
			}
		} else {
			c.sendJSON("playback.finished", message.ID, map[string]any{"ok": true})
		}
	case "audio.overlay.start":
		if c.rejectDNDPlayback("audio.overlay.finished", "", map[string]any{
			"overlay_id": stringValue(payload["overlay_id"]),
			"group_id":   stringValue(payload["group_id"]),
		}) {
			return
		}
		foreground, _ := payload["foreground"].(map[string]any)
		ducking, _ := payload["ducking"].(map[string]any)
		finish, _ := payload["finish"].(map[string]any)
		req := OverlayRequest{
			OverlayID:             stringValue(payload["overlay_id"]),
			GroupID:               stringValue(payload["group_id"]),
			URL:                   stringValue(foreground["url"]),
			Kind:                  stringValue(foreground["kind"]),
			VolumePercent:         clamp(intValue(foreground["volume_percent"], 100), 0, 100),
			DuckingTargetPercent:  clamp(intValue(ducking["target_percent"], 20), 0, 100),
			DuckingAttack:         time.Duration(clamp(intValue(ducking["attack_ms"], 150), 0, 10000)) * time.Millisecond,
			DuckingRelease:        time.Duration(clamp(intValue(ducking["release_ms"], 350), 0, 10000)) * time.Millisecond,
			StopMediaWhenFinished: boolValue(finish["stop_media"]),
			BackgroundFadeOut:     time.Duration(clamp(intValue(finish["fade_ms"], 0), 0, 10000)) * time.Millisecond,
			StartAtUS:             int64Value(payload["start_at_us"], 0),
			ContinueConversation:  boolValue(payload["continue_conversation"]),
			ConversationID:        stringValue(payload["conversation_id"]),
			DirectionDegrees:      optionalDirection(payload["direction_degrees"]),
		}
		if req.OverlayID == "" {
			req.OverlayID = message.ID
		}
		if req.Kind == "" {
			req.Kind = "tts"
		}
		if req.URL == "" {
			c.sendJSON("audio.overlay.finished", "", map[string]any{
				"overlay_id": req.OverlayID, "group_id": req.GroupID,
				"ok": false, "error": "foreground.url is required",
			})
			return
		}
		c.applyReplyDirection(req.DirectionDegrees)
		c.startOverlay(req)
	case "audio.scene.start":
		if c.rejectDNDPlayback("audio.scene.finished", "", map[string]any{
			"scene_id": stringValue(payload["scene_id"]),
		}) {
			return
		}
		foreground, _ := payload["foreground"].(map[string]any)
		background, _ := payload["background"].(map[string]any)
		ducking, _ := payload["ducking"].(map[string]any)
		finish, _ := payload["finish"].(map[string]any)
		req := SceneRequest{
			SceneID:                 stringValue(payload["scene_id"]),
			ForegroundURL:           stringValue(foreground["url"]),
			ForegroundKind:          stringValue(foreground["kind"]),
			ForegroundVolumePercent: clamp(intValue(foreground["volume_percent"], 100), 0, 100),
			BackgroundURL:           stringValue(background["url"]),
			BackgroundVolumePercent: clamp(intValue(background["volume_percent"], 100), 0, 100),
			BackgroundLoop:          boolValueDefault(background["loop"], true),
			DuckingTargetPercent:    clamp(intValue(ducking["target_percent"], 20), 0, 100),
			DuckingAttack:           time.Duration(clamp(intValue(ducking["attack_ms"], 150), 0, 10000)) * time.Millisecond,
			DuckingRelease:          time.Duration(clamp(intValue(ducking["release_ms"], 350), 0, 10000)) * time.Millisecond,
			BackgroundFadeOut:       time.Duration(clamp(intValue(finish["fade_ms"], 350), 0, 10000)) * time.Millisecond,
		}
		if req.SceneID == "" {
			req.SceneID = message.ID
		}
		if req.ForegroundKind == "" {
			req.ForegroundKind = "tts"
		}
		if req.ForegroundURL == "" {
			c.sendJSON("audio.scene.finished", "", map[string]any{
				"scene_id": req.SceneID, "ok": false, "error": "foreground.url is required",
			})
			return
		}
		c.startScene(req)
	case "audio.scene.stop":
		c.stopScene(true)
	case "setup.reset", "provisioning.reset":
		hook := c.hooks.SetupReset
		if hook == nil {
			c.sendJSON(message.Type+".ack", message.ID, map[string]any{"ok": false, "error": "setup reset unavailable"})
			return
		}
		// Queue the acknowledgement before touching persistent networking.
		// ResetToSetup gives the writer 500 ms before Tater Linux performs its synced
		// reboot, while Tater intentionally forgets the old pairing at once.
		c.sendJSON(message.Type+".ack", message.ID, map[string]any{"ok": true})
		if err := hook(); err != nil {
			log.Printf("[tater-native] setup reset failed: %v", err)
		}
	case "ota.url":
		req := OTARequest{URL: stringValue(payload["url"]), SHA256: strings.ToLower(stringValue(payload["sha256"])), SizeBytes: int64(intValue(payload["size_bytes"], 0))}
		hook := c.hooks.OTA
		if hook == nil {
			c.sendJSON("ota.status", message.ID, map[string]any{"status": "error", "message": "OTA unavailable"})
			return
		}
		c.wakeTransferBusy.Add(1)
		go func() {
			defer c.wakeTransferBusy.Add(-1)
			report := func(status string, progress int, detail string) {
				body := map[string]any{"status": status, "progress": clamp(progress, 0, 100)}
				if detail != "" {
					body["message"] = detail
				}
				c.sendJSON("ota.status", message.ID, body)
			}
			report("downloading", 0, "")
			if err := hook(context.Background(), req, report); err != nil {
				report("error", 0, err.Error())
				return
			}
			report("ready", 100, "Firmware installed; restarting")
		}()
	case "ota.system.url":
		req := OTARequest{URL: stringValue(payload["url"]), SHA256: strings.ToLower(stringValue(payload["sha256"])), SizeBytes: int64(intValue(payload["size_bytes"], 0))}
		hook := c.hooks.SystemOTA
		if hook == nil {
			c.sendJSON("ota.status", message.ID, map[string]any{"status": "error", "message": "System OTA unavailable"})
			return
		}
		c.wakeTransferBusy.Add(1)
		go func() {
			defer c.wakeTransferBusy.Add(-1)
			report := func(status string, progress int, detail string) {
				body := map[string]any{"status": status, "progress": clamp(progress, 0, 100)}
				if detail != "" {
					body["message"] = detail
				}
				c.sendJSON("ota.status", message.ID, body)
			}
			report("downloading", 0, "")
			if err := hook(context.Background(), req, report); err != nil {
				report("error", 0, err.Error())
				return
			}
			report("ready", 100, "Tater Linux installed; restarting into its trial slot")
		}()
	case "ping":
		c.sendJSON("pong", message.ID, map[string]any{"ok": true})
	case "error":
		log.Printf("[tater-native] server error: %s", stringValue(payload["error"]))
	}
}

// voiceEventStatePayload flattens the versioned voice.event data object for
// local state consumers. Tater sends tool identity and its spoken progress
// line inside data; retaining only the envelope made screen targets lose both.
func voiceEventStatePayload(payload map[string]any, event string) map[string]any {
	statePayload := copyMap(payload)
	if data, ok := payload["data"].(map[string]any); ok {
		for key, value := range data {
			statePayload[key] = value
		}
	}
	statePayload["event"] = event
	return statePayload
}

func toolVisualPayload(payload map[string]any) bool {
	ttsKind := strings.ToLower(strings.TrimSpace(stringValue(payload["tts_kind"])))
	visualMode := strings.ToLower(strings.TrimSpace(stringValue(payload["visual_mode"])))
	stateAfter := strings.ToLower(strings.TrimSpace(stringValue(payload["state_after"])))
	return ttsKind == "tool" || ttsKind == "tool_progress" ||
		visualMode == "tool_call" || stateAfter == "tool_call"
}

func int64Value(value any, fallback int64) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed
		}
	}
	return fallback
}

func boolValueDefault(value any, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return boolValue(value)
}

func copyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func clamp(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}
