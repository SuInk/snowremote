package platform

// aacSampleRates are MPEG-4 AudioSpecificConfig samplingFrequencyIndex rates (ISO/IEC 14496-3).
var aacSampleRates = [...]int{
	96000, 88200, 64000, 48000, 44100, 32000, 24000,
	22050, 16000, 12000, 11025, 8000, 7350,
}

// aacSpecificConfig builds the 2-byte MPEG-4 AAC-LC AudioSpecificConfig for sampleRate and channels.
func aacSpecificConfig(sampleRate, channels int) []byte {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	if channels > 2 {
		channels = 2
	}
	freqIdx := 3 // 48000 Hz default
	bestDiff := 1 << 30
	for i, r := range aacSampleRates {
		d := sampleRate - r
		if d < 0 {
			d = -d
		}
		if d < bestDiff {
			bestDiff = d
			freqIdx = i
		}
	}
	// audioObjectType=2 (AAC-LC, 5 bits) | samplingFrequencyIndex (4 bits) | channelConfiguration (4 bits) | 000 (3 bits)
	v := uint16(2)<<11 | uint16(freqIdx)<<7 | uint16(channels)<<3
	return []byte{byte(v >> 8), byte(v)}
}

// stripADTSHeader removes an optional 7- or 9-byte ADTS header if present, returning the raw AAC-LC access unit.
func stripADTSHeader(pkt []byte) []byte {
	if len(pkt) >= 7 && pkt[0] == 0xff && (pkt[1]&0xf6) == 0xf0 {
		hdr := 7
		if pkt[1]&0x01 == 0 {
			hdr = 9 // protection_absent == 0 -> 16-bit CRC follows
		}
		if len(pkt) > hdr {
			return pkt[hdr:]
		}
	}
	return pkt
}
