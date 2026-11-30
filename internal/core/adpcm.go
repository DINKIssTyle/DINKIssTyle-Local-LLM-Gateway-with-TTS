package core

import (
	"encoding/binary"
	"fmt"
)

var imaIndexTable = [16]int{
	-1, -1, -1, -1, 2, 4, 6, 8,
	-1, -1, -1, -1, 2, 4, 6, 8,
}

var imaStepTable = [89]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17,
	19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
	50, 55, 60, 66, 73, 80, 88, 97, 107, 118,
	130, 143, 157, 173, 190, 209, 230, 253, 279, 307,
	337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066,
	2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358,
	5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899,
	15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767,
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// encodeIMAADPCM encodes little-endian 16-bit mono PCM into a self-contained
// 4-byte-header IMA-ADPCM block (~4x compression).
// Header layout:
//   bytes 0..1: int16 initial sample (predictor)
//   byte  2:    uint8 initial step index (0..88)
//   byte  3:    uint8 flags (bit 0 = 1 if encoded nibble count is odd)
func encodeIMAADPCM(pcm []byte) []byte {
	samples := len(pcm) / 2
	if samples == 0 {
		return nil
	}
	first := int(int16(binary.LittleEndian.Uint16(pcm[0:2])))
	nibbles := samples - 1
	out := make([]byte, 4+(nibbles+1)/2)
	binary.LittleEndian.PutUint16(out[0:2], uint16(int16(first)))
	out[2] = 0
	if nibbles%2 == 1 {
		out[3] = 1
	}

	predictor := first
	index := 0
	for i := 0; i < nibbles; i++ {
		sample := int(int16(binary.LittleEndian.Uint16(pcm[(i+1)*2 : (i+2)*2])))
		step := imaStepTable[index]
		diff := sample - predictor
		code := 0
		if diff < 0 {
			code = 8
			diff = -diff
		}
		vpdiff := step >> 3
		if diff >= step {
			code |= 4
			diff -= step
			vpdiff += step
		}
		step >>= 1
		if diff >= step {
			code |= 2
			diff -= step
			vpdiff += step
		}
		step >>= 1
		if diff >= step {
			code |= 1
			vpdiff += step
		}
		if code&8 != 0 {
			predictor -= vpdiff
		} else {
			predictor += vpdiff
		}
		predictor = clampInt(predictor, -32768, 32767)
		index = clampInt(index+imaIndexTable[code], 0, 88)

		byteIdx := 4 + i/2
		if i%2 == 0 {
			out[byteIdx] = byte(code & 0x0f)
		} else {
			out[byteIdx] |= byte((code & 0x0f) << 4)
		}
	}
	return out
}

// decodeIMAADPCM decodes a block produced by encodeIMAADPCM back to
// little-endian 16-bit mono PCM.
func decodeIMAADPCM(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("invalid ADPCM block: too short")
	}
	predictor := int(int16(binary.LittleEndian.Uint16(data[0:2])))
	index := int(data[2])
	if index > 88 {
		return nil, fmt.Errorf("invalid ADPCM step index: %d", index)
	}
	oddTail := (data[3] & 1) == 1
	nibbleBytes := len(data) - 4
	nibbles := nibbleBytes * 2
	if oddTail {
		if nibbles == 0 {
			return nil, fmt.Errorf("invalid ADPCM odd-tail flag on empty payload")
		}
		nibbles--
	}
	totalSamples := 1 + nibbles
	if totalSamples > 480064 {
		return nil, fmt.Errorf("ADPCM block exceeds maximum audio length")
	}

	out := make([]byte, totalSamples*2)
	binary.LittleEndian.PutUint16(out[0:2], uint16(int16(predictor)))
	for i := 0; i < nibbles; i++ {
		b := data[4+i/2]
		var code int
		if i%2 == 0 {
			code = int(b & 0x0f)
		} else {
			code = int((b >> 4) & 0x0f)
		}
		step := imaStepTable[index]
		vpdiff := step >> 3
		if code&4 != 0 {
			vpdiff += step
		}
		if code&2 != 0 {
			vpdiff += step >> 1
		}
		if code&1 != 0 {
			vpdiff += step >> 2
		}
		if code&8 != 0 {
			predictor -= vpdiff
		} else {
			predictor += vpdiff
		}
		predictor = clampInt(predictor, -32768, 32767)
		index = clampInt(index+imaIndexTable[code], 0, 88)
		binary.LittleEndian.PutUint16(out[(i+1)*2:(i+2)*2], uint16(int16(predictor)))
	}
	return out, nil
}
