package timeline

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"DubMan/internal/model"
)

// 方案 §4.1：派生链断裂（来源素材不存在）不得参与混音，必须在渲染前报错。
func TestCompilerRejectsBrokenDerivation(t *testing.T) {
	assets := []model.Asset{
		{ID: "derived", Type: model.AssetAudio, Path: "/tmp/derived.wav", DurationNS: 1e9,
			DerivedFrom: &model.Derivation{SourceAssetID: "ghost"}},
	}
	tl := derivationTimeline("derived", 1e9)
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil)
	if !errors.Is(err, ErrAssetMissing) {
		t.Fatalf("err = %v, want ErrAssetMissing", err)
	}
	if fm.called != 0 {
		t.Fatal("mixer must not run when derivation chain is broken")
	}
}

// 来源素材存在但没有路径：同样属于断链，不能靠"存在即通过"蒙混。
func TestCompilerRejectsDerivationSourceWithoutPath(t *testing.T) {
	assets := []model.Asset{
		{ID: "source", Type: model.AssetAudio, DurationNS: 2e9}, // 缺少 Path
		{ID: "derived", Type: model.AssetAudio, Path: "/tmp/derived.wav", DurationNS: 1e9,
			DerivedFrom: &model.Derivation{SourceAssetID: "source"}},
	}
	tl := derivationTimeline("derived", 1e9)
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	if err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); !errors.Is(err, ErrAssetMissing) {
		t.Fatalf("err = %v, want ErrAssetMissing", err)
	}
	if fm.called != 0 {
		t.Fatal("mixer must not run when derivation source has no path")
	}
}

// 多级派生链完整时必须放行（校验每一跳，但不要求链尾能直接播放祖先）。
func TestCompilerAcceptsCompleteDerivation(t *testing.T) {
	assets := []model.Asset{
		{ID: "root", Type: model.AssetAudio, Path: "/tmp/root.wav", DurationNS: 3e9},
		{ID: "take", Type: model.AssetAudio, Path: "/tmp/take.wav", DurationNS: 2e9,
			DerivedFrom: &model.Derivation{SourceAssetID: "root", Model: "tts"}},
		{ID: "version", Type: model.AssetAudio, Path: "/tmp/version.wav", DurationNS: 1e9,
			DerivedFrom: &model.Derivation{SourceAssetID: "take", Model: "vc"}},
	}
	tl := derivationTimeline("version", 1e9)
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	if err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatalf("complete derivation chain rejected: %v", err)
	}
	if fm.called != 1 || len(fm.gotConfig.Tracks) != 1 {
		t.Fatalf("mixer calls = %d, tracks = %+v", fm.called, fm.gotConfig.Tracks)
	}
}

// 文本合成的 take 没有源素材（SourceAssetID 为空）：不触发派生链校验。
func TestCompilerIgnoresRootDerivations(t *testing.T) {
	assets := []model.Asset{
		{ID: "take_1", Type: model.AssetAudio, Path: "/tmp/take.wav", DurationNS: 1e9,
			DerivedFrom: &model.Derivation{Model: "cosyvoice3", Params: "sig"}},
	}
	tl := derivationTimeline("take_1", 1e9)
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	if err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatalf("root derivation should not be validated against a source asset: %v", err)
	}
	if fm.called != 1 {
		t.Fatalf("mixer calls = %d, want 1", fm.called)
	}
}

func TestResolveDerivationClosure(t *testing.T) {
	universe := []model.Asset{
		{ID: "root"},
		{ID: "take_1", DerivedFrom: &model.Derivation{SourceAssetID: "root"}},
		{ID: "version_asset", DerivedFrom: &model.Derivation{SourceAssetID: "take_1"}},
		{ID: "unrelated"},
	}
	got := ResolveDerivationClosure(
		[]model.Asset{{ID: "version_asset"}},
		universe,
	)
	ids := map[string]bool{}
	for _, a := range got {
		ids[a.ID] = true
	}
	if !ids["version_asset"] || !ids["take_1"] || !ids["root"] {
		t.Fatalf("closure missing ancestors: %v", ids)
	}
	if ids["unrelated"] {
		t.Fatal("closure must not include unrelated assets")
	}
	if len(got) != 3 {
		t.Fatalf("closure len = %d, want 3: %v", len(got), ids)
	}
}

// 祖先缺失时不崩溃：只返回已有部分，由 Compiler 给出可诊断错误。
func TestResolveDerivationClosureMissingAncestor(t *testing.T) {
	universe := []model.Asset{{ID: "root"}}
	got := ResolveDerivationClosure([]model.Asset{{
		ID: "orphan", DerivedFrom: &model.Derivation{SourceAssetID: "ghost"},
	}}, universe)
	if len(got) != 1 || got[0].ID != "orphan" {
		t.Fatalf("missing ancestor should be tolerated: %v", got)
	}
}

// 环引用不能让闭包求解死循环。
func TestResolveDerivationClosureCycle(t *testing.T) {
	universe := []model.Asset{
		{ID: "a", DerivedFrom: &model.Derivation{SourceAssetID: "b"}},
		{ID: "b", DerivedFrom: &model.Derivation{SourceAssetID: "a"}},
	}
	got := ResolveDerivationClosure([]model.Asset{universe[0]}, universe)
	if len(got) != 2 {
		t.Fatalf("cycle closure len = %d, want 2: %v", len(got), got)
	}
}

func derivationTimeline(assetID string, durationNS int64) model.Timeline {
	return model.Timeline{
		DurationNS: 5e9, Version: 1,
		Tracks: []model.Track{{
			ID: "track", Type: model.TrackAudio, Enabled: true, Volume: 1,
			Clips: []model.Clip{{
				ID: "clip", AssetID: assetID, StartNS: 0,
				SourceOutNS: durationNS, Volume: 1, Enabled: true,
			}},
		}},
	}
}
