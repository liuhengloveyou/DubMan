package align

import (
	"math"
	"testing"
)

const ns = int64(1_000_000)

func opts(enabled bool) Options {
	return Options{Enabled: enabled}
}

// 目标区间 [10s, 15s)，时长 5s。
func target5s() Target {
	return Target{StartNS: 10 * 1e9, EndNS: 15 * 1e9}
}

func TestAlignL0Exact(t *testing.T) {
	cases := []struct {
		name    string
		tgt     Target
		srcDur  int64
		wantLvl string
	}{
		{"完全一致", target5s(), 5 * 1e9, "L0"},
		{"差 1% 之内", target5s(), 5*1e9 + 40*ns, "L0"},                           // 40ms < 3%*5s=150ms
		{"短句走绝对上限", Target{StartNS: 0, EndNS: 300 * ns}, 300*ns + 60*ns, "L0"}, // 60ms < 80ms 绝对上限
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Align(c.srcDur, c.tgt, nil, opts(true))
			if got.Level != c.wantLvl {
				t.Fatalf("level = %s, want %s", got.Level, c.wantLvl)
			}
			if got.Rate != 1 {
				t.Fatalf("rate = %v, want 1", got.Rate)
			}
			if got.OverflowNS != 0 {
				t.Fatalf("overflow = %d, want 0", got.OverflowNS)
			}
		})
	}
}

func TestAlignL0AbsoluteLimit(t *testing.T) {
	// 目标 100ms：70ms 的差相对比例高达 70%，但绝对值 ≤ 80ms，
	// 绝对上限生效 → L0。这保证极短句不会被过度变速。
	tgt := Target{StartNS: 0, EndNS: 100 * ns}
	got := Align(170*ns, tgt, nil, opts(true))
	if got.Level != "L0" {
		t.Fatalf("level = %s, want L0（绝对上限生效）", got.Level)
	}
	// 差 90ms 超过 80ms 绝对上限，且 1.9x 远超 ±12%：无静音可裁 → L3。
	got = Align(190*ns, tgt, nil, opts(true))
	if got.Level != "L3" {
		t.Fatalf("level = %s, want L3", got.Level)
	}
	if got.Rate != 1 {
		t.Fatalf("L3 rate = %v, want 1", got.Rate)
	}
}

func TestAlignL1WithinBand(t *testing.T) {
	// 5.6s 音频 / 5s 目标 = 1.12，恰好在边界上。
	got := Align(int64(5.6*1e9), target5s(), nil, opts(true))
	if got.Level != "L1" {
		t.Fatalf("level = %s, want L1", got.Level)
	}
	if got.Rate < 1.119 || got.Rate > 1.121 {
		t.Fatalf("rate = %v, want ≈1.12", got.Rate)
	}
	if got.ResultDurationNS != 5*1e9 {
		t.Fatalf("result duration = %d, want 5s", got.ResultDurationNS)
	}
	// 偏短方向：4.4s / 5s = 0.88。
	got = Align(int64(4.4*1e9), target5s(), nil, opts(true))
	if got.Level != "L1" || got.Rate < 0.879 || got.Rate > 0.881 {
		t.Fatalf("level=%s rate=%v, want L1 ≈0.88", got.Level, got.Rate)
	}
}

func TestAlignL1DisabledKeepsOriginal(t *testing.T) {
	// “保持原始韵律”：5.6s 音频不加速，原样放置；偏长报告越界。
	got := Align(int64(5.6*1e9), target5s(), nil, opts(false))
	if got.Level != "L3" {
		t.Fatalf("level = %s, want L3", got.Level)
	}
	if got.Rate != 1 {
		t.Fatalf("rate = %v, want 1", got.Rate)
	}
	if got.ResultDurationNS != int64(5.6*1e9) {
		t.Fatalf("result = %d, want 完整 5.6s", got.ResultDurationNS)
	}
	if got.OverflowNS != int64(0.6*1e9) {
		t.Fatalf("overflow = %d, want 0.6s", got.OverflowNS)
	}
	// 偏短时不算越界：留白即可。
	got = Align(int64(4.0*1e9), target5s(), nil, opts(false))
	if got.Level != "L0" || got.OverflowNS != 0 {
		t.Fatalf("偏短应原样放置 L0，got level=%s overflow=%d", got.Level, got.OverflowNS)
	}
}

// 素材：500ms 头静音 + 语音 + 800ms 尾静音 = 5.8s。
func valleys58s() []Valley {
	return []Valley{
		{InNS: 0, OutNS: 500 * ns},
		{InNS: int64(5.0 * 1e9), OutNS: int64(5.8 * 1e9)},
	}
}

func TestAlignL2TrimsSilence(t *testing.T) {
	// 5.8s 音频 / 5s 目标 = 1.16，超 ±12%；钳到 1.12 后播放 ≈5.179s，
	// 还超 ≈179ms。头静音 500ms、尾静音 800ms 各受 150ms 单次上限约束，
	// 合计可裁 300ms > 179ms → L2 命中。
	got := Align(int64(5.8*1e9), target5s(), valleys58s(), opts(true))
	if got.Level != "L2" {
		t.Fatalf("level = %s, want L2（rate=%.3f trimIn=%d trimOut=%d）", got.Level, got.Rate, got.TrimInNS, got.TrimOutNS)
	}
	if got.TrimInNS <= 0 && got.TrimOutNS <= 0 {
		t.Fatal("L2 必须裁掉静音")
	}
	if got.TrimInNS > 150*ns || got.TrimOutNS > 150*ns {
		t.Fatalf("单次裁剪超过 150ms 上限：in=%d out=%d", got.TrimInNS, got.TrimOutNS)
	}
	total := got.TrimInNS + got.TrimOutNS
	limit := int64(0.20 * float64(5.8*1e9))
	if total > limit {
		t.Fatalf("累计裁剪 %d 超过 20%% 上限 %d", total, limit)
	}
	if got.OverflowNS != 0 {
		t.Fatalf("overflow = %d, want 0", got.OverflowNS)
	}
	// L2 保留钳界速率：韵律变化不超过 ±12%。
	if got.Rate < 1.119 || got.Rate > 1.121 {
		t.Fatalf("rate = %v, want ≈1.12", got.Rate)
	}
	// 裁剪量定义在源时间域，播放时长必须按 rate 换算回来（不是直接相减）。
	// 5800ms - 200ms 裁剪后 / 1.12 ≈ 5000ms。
	wantDur := int64(math.Round(5600.0 / 1.12 * 1e6))
	if got.ResultDurationNS < wantDur-2*ns || got.ResultDurationNS > wantDur+2*ns {
		t.Fatalf("result duration = %d, want ≈%d（源时间裁剪需换算 rate）", got.ResultDurationNS, wantDur)
	}
}

// 中间静音谷不得被当作尾部裁剪：裁剪必须在语音结束之后。
func TestAlignL2RejectsInteriorValleyAsTail(t *testing.T) {
	// 5.8s 素材，最后一个谷只到 5.2s，后面还有 600ms 语音。
	got := Align(int64(5.8*1e9), target5s(), []Valley{
		{InNS: 0, OutNS: 500 * ns},
		{InNS: int64(4.4 * 1e9), OutNS: int64(5.2 * 1e9)},
	}, opts(true))
	// 中段静音不得裁剪；5.8s/5s=1.16 在强制适配带内 → L2F 完整保留。
	if got.TrimOutNS != 0 {
		t.Fatalf("中段静音不得裁剪：trimOut=%d", got.TrimOutNS)
	}
	if got.Level != "L2F" {
		t.Fatalf("level = %s, want L2F（强制适配兜底）", got.Level)
	}
	if got.Rate <= 1.12 || got.Rate > 2.0 {
		t.Fatalf("L2F rate = %v, want (1.12, 2.0]", got.Rate)
	}
	// 头部 500ms 谷可裁（受 150ms 上限），语音主体完整：5.8s−150ms。
	if got.SpeechDurationNS != int64(5.65*1e9) {
		t.Fatalf("L2F 语音时长（扣头部静音）= %d, want 5.65s", got.SpeechDurationNS)
	}
}

func TestAlignL2SinglePauseCap(t *testing.T) {
	// 超时 1s，尾静音 100ms、头静音 300ms 都受限裁不完；
	// 6s/5s=1.2 在强制适配硬上限 2.0 之内 → L2F 完整适配，不重叠。
	got := Align(int64(6.0*1e9), target5s(), []Valley{
		{InNS: 0, OutNS: 300 * ns},
		{InNS: int64(5.9 * 1e9), OutNS: 6 * 1e9},
	}, opts(true))
	if got.Level != "L2F" {
		t.Fatalf("level = %s, want L3", got.Level)
	}
	if got.Rate <= 1.12 || got.Rate > 2.0 {
		t.Fatalf("L2F rate = %v, want (1.12, 2.0]", got.Rate)
	}
	if got.ResultDurationNS != 5*1e9 || got.OverflowNS != 0 {
		t.Fatalf("L2F 应恰好适配窗口且不溢出：dur=%d overflow=%d", got.ResultDurationNS, got.OverflowNS)
	}
}

func TestAlignL2FKeepsInterLinePause(t *testing.T) {
	// 台词区间 5s，但下一句 1s 后才开始。旧算法会把片段放长到 6s，
	// 吃掉整段句间留白；新算法必须收在 5s 内：起点和时长由台词时间决定。
	tgt := Target{StartNS: 10 * 1e9, EndNS: 15 * 1e9, LimitNS: 16 * 1e9}
	got := Align(int64(6.0*1e9), tgt, nil, opts(true))
	if got.Level != "L2F" {
		t.Fatalf("level = %s, want L2F", got.Level)
	}
	if got.ResultDurationNS != 5*1e9 {
		t.Fatalf("result duration = %d, want 5s（不得占用句间停顿）", got.ResultDurationNS)
	}
	if got.SpillNS != 0 || got.OverflowNS != 0 {
		t.Fatalf("spill/overflow = %d/%d, want 0/0", got.SpillNS, got.OverflowNS)
	}
	if got.Rate < 1.199 || got.Rate > 1.201 {
		t.Fatalf("rate = %v, want ≈1.2", got.Rate)
	}
}

func TestAlignL3NeverCutsSpeech(t *testing.T) {
	// 12s 音频 / 5s 目标 = 2.4，超过强制适配硬上限 2.0 → L3。
	got := Align(int64(12.0*1e9), target5s(), nil, opts(true))
	if got.Level != "L3" {
		t.Fatalf("level = %s, want L3", got.Level)
	}
	if got.TrimInNS != 0 || got.TrimOutNS != 0 {
		t.Fatal("L3 不应产生裁剪")
	}
	if got.Rate != 1 || got.ResultDurationNS != int64(12.0*1e9) || got.OverflowNS != int64(7.0*1e9) {
		t.Fatalf("L3 应原速完整保留并报告溢出：rate=%v dur=%d overflow=%d", got.Rate, got.ResultDurationNS, got.OverflowNS)
	}
}

func TestAlignInvalidTarget(t *testing.T) {
	// 无台词时间：原样放置，不加速、不裁剪。
	for _, tgt := range []Target{
		{StartNS: 0, EndNS: 0},
		{StartNS: 5 * 1e9, EndNS: 5 * 1e9},
		{StartNS: 5 * 1e9, EndNS: 3 * 1e9}, // 逆向
	} {
		got := Align(int64(9.9*1e9), tgt, valleys58s(), opts(true))
		if got.Level != "L0" || got.Rate != 1 || got.TrimInNS != 0 {
			t.Fatalf("无效目标应 L0 原样：level=%s rate=%v trim=%d", got.Level, got.Rate, got.TrimInNS)
		}
	}
}

func TestAlignZeroSource(t *testing.T) {
	got := Align(0, target5s(), nil, opts(true))
	if got.Level != "L0" || got.ResultDurationNS != 0 {
		t.Fatalf("零时长应安全返回：got %+v", got)
	}
}

func TestAlignReproducible(t *testing.T) {
	// 方案要求：相同输入得到相同结果。
	a := Align(int64(5.8*1e9), target5s(), valleys58s(), opts(true))
	b := Align(int64(5.8*1e9), target5s(), valleys58s(), opts(true))
	if a != b {
		t.Fatalf("对齐不可复现：\n%+v\n%+v", a, b)
	}
}

func TestDetectValleys(t *testing.T) {
	// 1kHz 采样，每样本 1ms。0–100ms 静音，100–150ms 有声，
	// 150–300ms 静音，300–400ms 有声。
	rate := 1000
	samples := make([]float32, 400)
	for i := 100; i < 150; i++ {
		samples[i] = 0.9
	}
	for i := 300; i < 400; i++ {
		samples[i] = 0.5
	}
	valleys := DetectValleys(samples, 0.05, 20, rate)
	if len(valleys) != 2 {
		t.Fatalf("谷数 = %d, want 2: %+v", len(valleys), valleys)
	}
	if valleys[0].InNS != 0 || valleys[0].OutNS != 100*ns {
		t.Fatalf("头谷 = %+v, want [0,100ms)", valleys[0])
	}
	if valleys[1].InNS != 150*ns || valleys[1].OutNS != 300*ns {
		t.Fatalf("中谷 = %+v, want [150ms,300ms)", valleys[1])
	}
}

func TestDetectValleysShortRunsIgnored(t *testing.T) {
	// 中段静音只有 10 帧 < silentFrames=20：不成谷；
	// 首尾整段静音（30 帧 / 60 帧）仍是合法谷。
	samples := make([]float32, 100)
	for i := 30; i < 40; i++ {
		samples[i] = 0.9
	}
	v := DetectValleys(samples, 0.05, 20, 1000)
	if len(v) != 2 {
		t.Fatalf("谷数 = %d, want 2: %+v", len(v), v)
	}
	if v[0].InNS != 0 || v[1].OutNS != 100*ns {
		t.Fatalf("首尾谷位置错误: %+v", v)
	}
}

func TestDetectValleysEmpty(t *testing.T) {
	if v := DetectValleys(nil, 0.05, 20, 1000); v != nil {
		t.Fatalf("空输入应返回 nil，got %+v", v)
	}
}

// 方案 §3.4 风险 D：谷位置必须按采样率有理换算。
// 22050Hz 下 1e9/22050 = 45351（先除后乘截断），长音频会累积漂移；
// 逐谷用 sampleIdx×1e9÷rate 不应产生可测偏差。
func TestDetectValleysSampleExactConversion(t *testing.T) {
	rate := 22050
	samples := make([]float32, rate) // 恰好 1s：0–0.4s 静音，0.4–1s 有声
	for i := int(float64(rate) * 0.4); i < rate; i++ {
		samples[i] = 0.9
	}
	valleys := DetectValleys(samples, 0.05, 1000, rate)
	if len(valleys) != 1 {
		t.Fatalf("谷数 = %d, want 1: %+v", len(valleys), valleys)
	}
	wantStart := int64(0)
	wantEnd := int64(0.4*float64(rate)) * int64(1_000_000_000) / int64(rate)
	if valleys[0].InNS != wantStart || valleys[0].OutNS != wantEnd {
		t.Fatalf("谷位置 = [%d, %d), want [%d, %d)", valleys[0].InNS, valleys[0].OutNS, wantStart, wantEnd)
	}
}

func TestAlignBoundsSilenceTrimmingToProtectSpeechTail(t *testing.T) {
	// 尾部低能量区可能包含气声、轻辅音或收音，能量检测不能据此裁掉整段。
	// 即使检测到 900ms 尾部静音，最多只允许裁 150ms，并保留最后 750ms。
	got := Align(5*1e9, target5s(), []Valley{
		{InNS: 0, OutNS: 900 * ns},
		{InNS: 4 * 1e9, OutNS: 5 * 1e9},
	}, opts(true))
	if got.TrimOutNS > 150*ns {
		t.Fatalf("tail trim = %d, exceeds 150ms safety cap", got.TrimOutNS)
	}
	if got.SourceDurationNS-got.TrimOutNS < 4_850*ns {
		t.Fatalf("too much source tail was removed: %+v", got)
	}
}

func TestAlignBoundsCombinedSilenceTrimming(t *testing.T) {
	got := Align(10*1e9, Target{StartNS: 0, EndNS: 10 * 1e9}, []Valley{
		{InNS: 0, OutNS: 900 * ns},
		{InNS: 9 * 1e9, OutNS: 10 * 1e9},
	}, opts(true))
	if got.TrimInNS > 150*ns || got.TrimOutNS > 150*ns {
		t.Fatalf("per-edge trim exceeded safety cap: %+v", got)
	}
	if got.TrimInNS+got.TrimOutNS > 2_000*ns {
		t.Fatalf("combined trim exceeded 20%% of source: %+v", got)
	}
}
