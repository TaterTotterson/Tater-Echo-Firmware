package taternative

import (
	"encoding/binary"
	"encoding/json"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// WakeRecording is immutable after handoff. Ranges are mono PCM16 samples.
// Trainer and verifier share PCM even when their intervals differ.
type WakeRecording struct {
	PCM                                     []byte
	VerificationOffset, VerificationSamples int
	CaptureOffset, CaptureSamples           int
}
type wakeStream struct {
	recording       *WakeRecording
	id              uint32
	flags           uint16
	metadata        []byte
	created         time.Time
	begun, done     bool
	phase, position int
}
type wakeStreamQueue struct {
	sync.Mutex
	jobs           []*wakeStream
	idleSince      time.Time
	backgroundNext time.Time
}

func (c *Client) wakeStreamingEnabled() bool {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return boolValue(c.settings["wake_audio_streaming"]) && intValue(c.settings["wake_audio_streaming_version"], 0) == 3
}
func (c *Client) queueWakeRecording(recording *WakeRecording, id uint32, flags uint16, word string, score float32) bool {
	if !c.connected.Load() || !c.wakeStreamingEnabled() || recording == nil || len(recording.PCM) < trainerMinimumCaptureBytes || len(recording.PCM)%2 != 0 {
		return false
	}
	owned := *recording // retain PCM without mutating the caller
	recording = &owned
	samples := len(recording.PCM) / 2
	window, start := recording.VerificationSamples, recording.VerificationOffset
	if flags&2 == 0 {
		window, start = 0, 0
	}
	if samples > 128000 || window < 0 || window > 32000 || start < 0 || start+window > samples || (flags&2 != 0 && window == 0) {
		return false
	}
	if recording.CaptureSamples == 0 {
		recording.CaptureSamples = samples
	}
	if recording.CaptureOffset < 0 || recording.CaptureSamples < 1 || recording.CaptureOffset+recording.CaptureSamples > samples {
		return false
	}
	c.stateMu.RLock()
	threshold := numberValue(c.settings["wake_threshold"], 0)
	c.stateMu.RUnlock()
	name, _ := c.Identity()
	meta, err := json.Marshal(map[string]any{"source_device": name, "wake_word": word,
		"max_probability": score, "average_probability": score, "probability_cutoff": threshold,
		"peak_probability_cutoff": threshold, "active_windows": 1, "min_active_windows": 1,
		"detection_profile": "echo_micro_wake_word", "verification_samples": window,
		"verification_offset": start, "capture_offset": recording.CaptureOffset, "capture_samples": recording.CaptureSamples})
	if err != nil || len(meta) > 1024 {
		return false
	}
	c.wakeStreams.Lock()
	defer c.wakeStreams.Unlock()
	if !c.connected.Load() || len(c.wakeStreams.jobs) >= 2 {
		return false
	}
	if len(c.wakeStreams.jobs) == 0 {
		c.wakeStreams.idleSince = time.Now()
	}
	c.wakeStreams.jobs = append(c.wakeStreams.jobs, &wakeStream{recording: recording, id: id, flags: flags, metadata: meta, created: time.Now()})
	select {
	case c.wakeStreamReady <- struct{}{}:
	default:
	}
	return true
}
func (job *wakeStream) urgent() bool { return job.flags&2 != 0 && job.phase == 0 && !job.done }
func (job *wakeStream) packet(kind byte, offset int, body []byte, meta int) outbound {
	data := make([]byte, 32+len(body))
	copy(data, "TWA3")
	data[4] = 3
	data[5] = kind
	binary.LittleEndian.PutUint16(data[6:8], job.flags)
	values := []uint32{job.id, SampleRate, uint32(len(job.recording.PCM) / 2), 0, uint32(offset), uint32(meta)}
	if job.flags&2 != 0 {
		values[3] = uint32(job.recording.VerificationSamples)
	}
	for i, v := range values {
		binary.LittleEndian.PutUint32(data[8+i*4:12+i*4], v)
	}
	copy(data[32:], body)
	return outbound{kind: websocket.BinaryMessage, data: data}
}
func (job *wakeStream) next(idle bool, now time.Time) (outbound, bool) {
	if job.done {
		return outbound{}, false
	}
	if now.Sub(job.created) >= 60*time.Second {
		job.done = true
		return job.packet(4, 0, nil, 0), true
	}
	if !job.urgent() && !idle {
		return outbound{}, false
	}
	if !job.begun {
		job.begun = true
		return job.packet(1, 0, job.metadata, len(job.metadata)), true
	}
	start, window := 0, 0
	if job.flags&2 != 0 {
		start, window = job.recording.VerificationOffset, job.recording.VerificationSamples
	}
	ranges := [3][2]int{{start, window}, {0, start}, {start + window, len(job.recording.PCM)/2 - start - window}}
	for job.phase < 3 && job.position == ranges[job.phase][1] {
		job.phase++
		job.position = 0
	}
	if job.phase > 0 && job.flags&12 == 0 {
		job.done = true
		return outbound{}, false
	}
	if job.phase > 0 && !idle {
		return outbound{}, false
	}
	if job.phase >= 3 {
		job.done = true
		return job.packet(3, 0, nil, 0), true
	}
	offset := ranges[job.phase][0] + job.position
	count := ranges[job.phase][1] - job.position
	if count > 512 {
		count = 512
	}
	frame := job.packet(2, offset, job.recording.PCM[offset*2:(offset+count)*2], 0)
	job.position += count
	if job.phase == 0 && job.position == window {
		job.phase = 1
		job.position = 0
	}
	return frame, true
}
func (c *Client) nextWakeAudio(now time.Time) (outbound, bool) {
	c.wakeStreams.Lock()
	empty := len(c.wakeStreams.jobs) == 0
	c.wakeStreams.Unlock()
	if empty {
		return outbound{}, false
	}
	c.stateMu.RLock()
	state := c.state
	c.stateMu.RUnlock()
	c.audioMu.Lock()
	busy := c.voiceActive || c.voicePending
	c.audioMu.Unlock()
	if hook := c.hooks.WakeAudioBusy; hook != nil {
		busy = busy || hook()
	}
	busy = busy || state != "idle" || c.satChatActive.Load() || c.wakeTransferBusy.Load() > 0
	if c.timers != nil {
		busy = busy || boolValue(c.timers.Status()["timer_ringing"])
	}
	c.wakeStreams.Lock()
	defer c.wakeStreams.Unlock()
	if busy || c.wakeStreams.idleSince.IsZero() {
		c.wakeStreams.idleSince = now
	}
	idle := !busy && now.Sub(c.wakeStreams.idleSince) >= 2*time.Second
	jobs := c.wakeStreams.jobs[:0]
	for _, job := range c.wakeStreams.jobs {
		if !job.done {
			jobs = append(jobs, job)
		}
	}
	c.wakeStreams.jobs = jobs
	for _, urgent := range []bool{true, false} {
		for _, job := range jobs {
			if job.urgent() == urgent {
				if !urgent && now.Before(c.wakeStreams.backgroundNext) {
					continue
				}
				if frame, ok := job.next(idle, now); ok {
					if !urgent {
						c.wakeStreams.backgroundNext = now.Add(10 * time.Millisecond)
					}
					return frame, true
				}
			}
		}
	}
	return outbound{}, false
}
func (c *Client) nextCaptureID() uint32 {
	c.verifyMu.Lock()
	defer c.verifyMu.Unlock()
	c.verifyNext++
	if c.verifyNext == 0 {
		c.verifyNext++
	}
	return c.verifyNext
}
