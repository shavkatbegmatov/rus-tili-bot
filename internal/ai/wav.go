package ai

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
)

// PCMToWAV prepends a standard 44-byte RIFF/WAVE header to raw little-endian PCM bytes.
func PCMToWAV(pcm []byte, sampleRate, channels, bitsPerSample int) []byte {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	if channels <= 0 {
		channels = 1
	}
	if bitsPerSample <= 0 {
		bitsPerSample = 16
	}

	byteRate := sampleRate * channels * (bitsPerSample / 8)
	blockAlign := channels * (bitsPerSample / 8)
	dataSize := len(pcm)
	chunkSize := 36 + dataSize

	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(chunkSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM audio format
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(buf[34:36], uint16(bitsPerSample))
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	copy(buf[44:], pcm)
	return buf
}

// EnsureWAV returns WAV-formatted audio, wrapping raw PCM (typically 24kHz mono 16-bit) when needed.
func EnsureWAV(data []byte, mimeType string) []byte {
	if len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")) {
		return data
	}
	lower := strings.ToLower(mimeType)
	if strings.Contains(lower, "wav") && len(data) >= 44 && bytes.Equal(data[0:4], []byte("RIFF")) {
		return data
	}
	rate := parseRate(lower, 24000)
	return PCMToWAV(data, rate, 1, 16)
}

func parseRate(mime string, fallback int) int {
	for _, part := range strings.Split(mime, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "rate=") {
			val := strings.TrimPrefix(part, "rate=")
			if n, err := strconv.Atoi(val); err == nil && n >= 8000 && n <= 96000 {
				return n
			}
		}
	}
	return fallback
}
