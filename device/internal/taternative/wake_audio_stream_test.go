package taternative

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"testing"
	"time"
)

func TestRangedWakeRecordingSendsSTTFirstAndOneCopyOfEverySample(t *testing.T) {
	c, err := New(Config{URL: "ws://test", DeviceID: "echo-test", DeviceName: "Echo"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_audio_streaming"] = true
	c.settings["wake_audio_streaming_version"] = 3
	c.stateMu.Unlock()
	pcm := make([]byte, 48640*2)
	for i := 0; i < len(pcm)/2; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(i))
	}
	recording := &WakeRecording{PCM: pcm, VerificationOffset: 8000, VerificationSamples: 32000, CaptureOffset: 320, CaptureSamples: 48000}
	if !c.queueWakeRecording(recording, 5, 7, "hey tater", .9) {
		t.Fatal("queue failed")
	}
	job := c.wakeStreams.jobs[0]
	if &job.recording.PCM[0] != &pcm[0] {
		t.Fatal("PCM copied")
	}
	var wire bytes.Buffer
	restored := make([]byte, len(pcm))
	seen := make([]bool, len(pcm)/2)
	count := 0
	for !job.done {
		frame, ok := job.next(!job.urgent(), time.Now())
		if !ok {
			continue
		}
		binary.Write(&wire, binary.LittleEndian, uint32(len(frame.data)))
		wire.Write(frame.data)
		if string(frame.data[:4]) != "TWA3" || len(frame.data) > 1056 {
			t.Fatal("bad frame")
		}
		if frame.data[5] != 2 {
			continue
		}
		offset := int(binary.LittleEndian.Uint32(frame.data[24:28]))
		body := frame.data[32:]
		if count < 32000 && offset != 8000+count {
			t.Fatalf("verification moved: %d", offset)
		}
		for i := offset; i < offset+len(body)/2; i++ {
			if seen[i] {
				t.Fatal("sample retransmitted")
			}
			seen[i] = true
			count++
		}
		copy(restored[offset*2:], body)
	}
	if count != 48640 || !bytes.Equal(restored, pcm) {
		t.Fatal("recording changed")
	}
	if path := os.Getenv("TATER_WAKE_AUDIO_WIRE_OUTPUT"); path != "" {
		if err := os.WriteFile(path, wire.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWakeStreamOptionalTailWaitsAndExpires(t *testing.T) {
	job := &wakeStream{recording: &WakeRecording{PCM: make([]byte, 96000), VerificationOffset: 32000, VerificationSamples: 16000}, flags: 7, id: 1, created: time.Now()}
	for job.urgent() {
		if _, ok := job.next(false, time.Now()); !ok {
			t.Fatal("STT stalled")
		}
	}
	if _, ok := job.next(false, time.Now()); ok {
		t.Fatal("training ignored idle gate")
	}
	frame, ok := job.next(false, job.created.Add(61*time.Second))
	if !ok || frame.data[5] != 4 || !job.done {
		t.Fatal("expiry did not cancel")
	}
}

func TestWakeStreamLivePriorityBusyAndReconnect(t *testing.T) {
	busy := true
	c, _ := New(Config{URL: "ws://test", DeviceID: "echo-test"}, Hooks{WakeAudioBusy: func() bool { return busy }})
	defer c.Close()
	c.connected.Store(true)
	c.stateMu.Lock()
	c.settings["wake_audio_streaming"] = true
	c.settings["wake_audio_streaming_version"] = 3
	c.stateMu.Unlock()
	recording := &WakeRecording{PCM: make([]byte, 96000), VerificationOffset: 32000, VerificationSamples: 16000, CaptureSamples: 48000}
	if !c.queueWakeRecording(recording, 1, 7, "hey tater", .9) {
		t.Fatal("queue failed")
	}
	c.sendBinary([]byte("live"))
	frame, err := c.nextOutbound(context.Background())
	if err != nil || string(frame.data) != "live" {
		t.Fatal("live audio lost priority")
	}
	for c.wakeStreams.jobs[0].urgent() {
		if _, ok := c.nextWakeAudio(time.Now()); !ok {
			t.Fatal("STT blocked by busy state")
		}
	}
	if _, ok := c.nextWakeAudio(time.Now().Add(3 * time.Second)); ok {
		t.Fatal("training sent while busy")
	}
	busy = false
	if _, ok := c.nextWakeAudio(time.Now().Add(6 * time.Second)); !ok {
		t.Fatal("idle trainer did not resume")
	}
	c.markDisconnected(nil)
	if len(c.wakeStreams.jobs) != 0 {
		t.Fatal("reconnect retained old recording")
	}
}
