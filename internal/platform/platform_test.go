package platform

import (
	"path/filepath"
	"testing"
)

func TestResolveSharedDir(t *testing.T) {
	support := filepath.Join(string(filepath.Separator), "Users", "me", "Library", "Application Support")
	cases := []struct {
		name     string
		userData string
		want     string
	}{
		{
			name:     "开发版去掉 Dev 后缀",
			userData: filepath.Join(support, "DubMan Dev"),
			want:     filepath.Join(support, "DubMan"),
		},
		{
			name:     "发布版保持不变",
			userData: filepath.Join(support, "DubMan"),
			want:     filepath.Join(support, "DubMan"),
		},
		{
			name:     "不含后缀的名字保持不变",
			userData: filepath.Join(support, "MyGo"),
			want:     filepath.Join(support, "MyGo"),
		},
		{
			name:     "Dev 结尾但不是独立后缀的目录保持不变",
			userData: filepath.Join(support, "DubManDev"),
			want:     filepath.Join(support, "DubManDev"),
		},
		{
			name:     "只改最后一级目录名",
			userData: filepath.Join(support, "My Dev", "DubMan Dev"),
			want:     filepath.Join(support, "My Dev", "DubMan"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveSharedDir(tc.userData); got != tc.want {
				t.Fatalf("ResolveSharedDir(%q) = %q, want %q", tc.userData, got, tc.want)
			}
		})
	}
}
