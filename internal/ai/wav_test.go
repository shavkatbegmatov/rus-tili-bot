package ai

import "testing"

func TestConcatWAVs(t *testing.T) {
	w1 := PCMToWAV(make([]byte, 2400*2), 24000, 1, 16)   // 100ms @ 24kHz
	w2 := PCMToWAV(make([]byte, 2205*2), 22050, 1, 16)   // 100ms @ 22.05kHz
	merged, err := ConcatWAVs([][]byte{w1, w2}, 250)     // +250ms silence => ~450ms @ 24kHz
	if err != nil {
		t.Fatalf("ConcatWAVs failed: %v", err)
	}
	rate, samples, err := parseWAVPCM(merged)
	if err != nil {
		t.Fatalf("parseWAVPCM merged: %v", err)
	}
	if rate != 24000 {
		t.Fatalf("expected target rate 24000, got %d", rate)
	}
	wantSamples := 2400 + 6000 + 2400
	if samplesLen := len(samples); samplesLen < wantSamples-5 || samplesLen > wantSamples+5 {
		t.Fatalf("expected ~%d samples, got %d", wantSamples, samplesLen)
	}
}
