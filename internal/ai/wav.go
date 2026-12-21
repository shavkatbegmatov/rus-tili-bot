package ai

import (
	"bytes"
	"encoding/binary"
	"errors"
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

// parseWAVPCM parses a standard RIFF/WAVE mono/stereo 16-bit PCM buffer into sample rate and mono int16 samples.
func parseWAVPCM(wav []byte) (int, []int16, error) {
	if len(wav) < 44 || !bytes.Equal(wav[0:4], []byte("RIFF")) || !bytes.Equal(wav[8:12], []byte("WAVE")) {
		return 0, nil, errors.New("not a RIFF/WAVE file")
	}
	var sampleRate, channels, bits int
	var pcmData []byte
	off := 12
	for off+8 <= len(wav) {
		id := string(wav[off : off+4])
		size := int(binary.LittleEndian.Uint32(wav[off+4 : off+8]))
		off += 8
		if size < 0 || off+size > len(wav) {
			break
		}
		chunk := wav[off : off+size]
		switch id {
		case "fmt ":
			if len(chunk) >= 16 {
				channels = int(binary.LittleEndian.Uint16(chunk[2:4]))
				sampleRate = int(binary.LittleEndian.Uint32(chunk[4:8]))
				bits = int(binary.LittleEndian.Uint16(chunk[14:16]))
			}
		case "data":
			pcmData = chunk
		}
		off += size
		if size%2 == 1 {
			off++
		}
	}
	if sampleRate <= 0 || channels <= 0 || bits != 16 || len(pcmData) < 2 {
		return 0, nil, errors.New("unsupported WAV format")
	}
	frameCount := len(pcmData) / (2 * channels)
	samples := make([]int16, frameCount)
	for i := 0; i < frameCount; i++ {
		var sum int32
		for ch := 0; ch < channels; ch++ {
			pos := (i*channels + ch) * 2
			sum += int32(int16(binary.LittleEndian.Uint16(pcmData[pos : pos+2])))
		}
		samples[i] = int16(sum / int32(channels))
	}
	return sampleRate, samples, nil
}

func resampleLinear(samples []int16, srcRate, dstRate int) []int16 {
	if srcRate == dstRate || len(samples) == 0 {
		return samples
	}
	outLen := int(int64(len(samples)) * int64(dstRate) / int64(srcRate))
	if outLen < 1 {
		outLen = 1
	}
	out := make([]int16, outLen)
	ratio := float64(srcRate) / float64(dstRate)
	for i := 0; i < outLen; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		if idx >= len(samples)-1 {
			out[i] = samples[len(samples)-1]
			continue
		}
		frac := pos - float64(idx)
		v := float64(samples[idx])*(1-frac) + float64(samples[idx+1])*frac
		out[i] = int16(v)
	}
	return out
}

// ConcatWAVs joins multiple 16-bit PCM WAV clips with pauseMs milliseconds of silence between them.
// If clips use different sample rates (e.g., Gemini 24kHz + Piper 22.05kHz), later clips are resampled
// linearly to match the first clip's sample rate.
func ConcatWAVs(wavs [][]byte, pauseMs int) ([]byte, error) {
	if len(wavs) == 0 {
		return nil, errors.New("no wav clips provided")
	}
	targetRate := 0
	var combined []int16
	for _, w := range wavs {
		rate, samples, err := parseWAVPCM(w)
		if err != nil {
			return nil, err
		}
		if targetRate == 0 {
			targetRate = rate
		} else {
			samples = resampleLinear(samples, rate, targetRate)
		}
		if len(combined) > 0 && pauseMs > 0 {
			silence := make([]int16, targetRate*pauseMs/1000)
			combined = append(combined, silence...)
		}
		combined = append(combined, samples...)
	}
	pcmBytes := make([]byte, len(combined)*2)
	for i, s := range combined {
		binary.LittleEndian.PutUint16(pcmBytes[i*2:i*2+2], uint16(s))
	}
	return PCMToWAV(pcmBytes, targetRate, 1, 16), nil
}
