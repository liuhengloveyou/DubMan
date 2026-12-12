// Package stem 实现人声/伴奏分离的产物校验与缓存键（方案 §8.1）。
//
// 分离模型本身由引擎提供；本包不假定任何具体模型，只保证分离结果满足
// 时间轴逐样本对齐、零相位偏移，并对明显的伴奏残留/人声泄漏给出警告。
// 警告不自动判定失败：最终取舍由用户在 A/B 试听后决定。
package stem

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
)

// Samples 是一路解码后的单声道 PCM。
type Samples struct {
	Data []float32
	Rate int
}

// Report 是分离产物的校验结论。
type Report struct {
	// SampleCount 是三路共同的采样点数（校验通过时）。
	SampleCount int
	// PhaseLagSamples 是最佳互相关 lag；非 0 表示存在延迟偏移。
	PhaseLagSamples int
	// VocalRMS / InstrumentalRMS 是活跃段的能量。
	VocalRMS        float64
	InstrumentalRMS float64
	// Warnings 是质量粗检警告，不阻止使用，但必须提示用户。
	Warnings []string
}

// Validate 校验源音轨、人声轨与伴奏轨是否逐样本对齐。
//
// 硬性失败（不可拉伸或补静音绕过）：
//   - 三路采样点数不一致；
//   - 混合轨与源轨存在非零相位/延迟偏移。
func Validate(source, vocal, instrumental Samples) (Report, error) {
	var rep Report
	if source.Rate <= 0 || vocal.Rate <= 0 || instrumental.Rate <= 0 {
		return rep, fmt.Errorf("分离产物采样率无效：%d/%d/%d", source.Rate, vocal.Rate, instrumental.Rate)
	}
	if source.Rate != vocal.Rate || source.Rate != instrumental.Rate {
		return rep, fmt.Errorf("分离产物采样率不一致：%d/%d/%d", source.Rate, vocal.Rate, instrumental.Rate)
	}
	n := len(source.Data)
	if len(vocal.Data) != n || len(instrumental.Data) != n {
		return rep, fmt.Errorf("分离产物采样点数不一致：源=%d 人声=%d 伴奏=%d（不允许拉伸或补静音）",
			n, len(vocal.Data), len(instrumental.Data))
	}
	rep.SampleCount = n
	if n == 0 {
		return rep, nil
	}

	mix := make([]float32, n)
	for i := 0; i < n; i++ {
		mix[i] = vocal.Data[i] + instrumental.Data[i]
	}
	maxLag := source.Rate / 100 // ±10ms
	if maxLag < 1 {
		maxLag = 1
	}
	if maxLag > n-1 {
		maxLag = n - 1
	}
	lag, score := bestLag(source.Data, mix, maxLag)
	rep.PhaseLagSamples = lag
	if lag != 0 && score > 0 {
		return rep, fmt.Errorf("分离产物存在 %d 个采样点（%.2fms）的相位/延迟偏移，必须为 0",
			lag, float64(lag)/float64(source.Rate)*1000)
	}

	// 只统计源音轨有声段的能量，避免长静音稀释比值。
	var vocalE, instE float64
	active := 0
	for i, s := range source.Data {
		if math.Abs(float64(s)) < 0.005 {
			continue
		}
		active++
		vocalE += float64(vocal.Data[i]) * float64(vocal.Data[i])
		instE += float64(instrumental.Data[i]) * float64(instrumental.Data[i])
	}
	if active > 0 {
		rep.VocalRMS = math.Sqrt(vocalE / float64(active))
		rep.InstrumentalRMS = math.Sqrt(instE / float64(active))
	}
	if rep.VocalRMS > 0 && rep.InstrumentalRMS > 0 {
		ratio := rep.VocalRMS / rep.InstrumentalRMS
		if ratio > 100 {
			rep.Warnings = append(rep.Warnings, "伴奏能量远低于人声，背景音乐可能丢失")
		} else if ratio < 0.01 {
			rep.Warnings = append(rep.Warnings, "人声能量远低于伴奏，可能为人声泄漏")
		}
	} else if active > 0 && rep.VocalRMS == 0 {
		rep.Warnings = append(rep.Warnings, "人声轨在源音轨有声段几乎无能量，请试听确认")
	} else if active > 0 && rep.InstrumentalRMS == 0 {
		rep.Warnings = append(rep.Warnings, "伴奏轨在源音轨有声段几乎无能量，背景音乐可能丢失")
	}
	return rep, nil
}

// bestLag 在 [-maxLag, maxLag] 上做归一化互相关，返回最佳 lag 与相关系数。
func bestLag(a, b []float32, maxLag int) (int, float64) {
	bestLagValue, best := 0, math.Inf(-1)
	var aEnergy float64
	for _, v := range a {
		aEnergy += float64(v) * float64(v)
	}
	if aEnergy == 0 {
		return 0, 0
	}
	for lag := -maxLag; lag <= maxLag; lag++ {
		var dot, bEnergy float64
		start, end := 0, len(a)
		if lag > 0 {
			end -= lag
		} else if lag < 0 {
			start -= lag
		}
		for i := start; i < end; i++ {
			x, y := float64(a[i]), float64(b[i+lag])
			dot += x * y
			bEnergy += y * y
		}
		if bEnergy == 0 || end <= start {
			continue
		}
		score := dot / math.Sqrt(aEnergy*bEnergy)
		if score > best {
			best, bestLagValue = score, lag
		}
	}
	return bestLagValue, best
}

// CacheKey 按源素材指纹 + 模型版本 + 参数生成缓存键（方案 §8.1）。
func CacheKey(sourceFingerprint, modelVersion, params string) string {
	sum := sha256.Sum256([]byte(sourceFingerprint + "\x00" + modelVersion + "\x00" + params))
	return hex.EncodeToString(sum[:])
}
