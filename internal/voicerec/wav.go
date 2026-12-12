// wav.go 是录音后端共享的 WAV 写入与电平计算辅助（无 cgo 依赖）。

package voicerec

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"sync/atomic"
)

type writerResult struct {
	dataBytes uint64
	err       error
}

func updatePeak(level *atomic.Uint64, pcm []byte) {
	var peak float64
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		value := math.Abs(float64(sample) / 32768.0)
		if value > peak {
			peak = value
		}
	}
	previous := math.Float64frombits(level.Load())
	if decayed := previous * 0.86; decayed > peak {
		peak = decayed
	}
	if peak > 1 {
		peak = 1
	}
	level.Store(math.Float64bits(peak))
}

func writeWAVHeader(file *os.File, sampleRate, channels uint32, dataBytes uint64) error {
	if sampleRate == 0 || channels == 0 {
		return errors.New("WAV 采样率或声道数无效")
	}
	if dataBytes > uint64(^uint32(0))-36 {
		return errors.New("录音文件超过标准 WAV 格式的 4 GB 限制")
	}
	blockAlign := channels * 2
	byteRate := sampleRate * blockAlign
	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(dataBytes)+36)
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(header[24:28], sampleRate)
	binary.LittleEndian.PutUint32(header[28:32], byteRate)
	binary.LittleEndian.PutUint16(header[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(dataBytes))
	_, err := file.WriteAt(header, 0)
	return err
}
