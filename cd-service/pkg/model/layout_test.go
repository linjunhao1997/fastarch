package model

import "testing"

func TestEffectiveLayout(t *testing.T) {
	cases := []struct {
		name     string
		pipeline Pipeline
		want     string
	}{
		{"显式 monorepo", Pipeline{Layout: LayoutMonorepo, Manifest: "fastarch.yaml"}, LayoutMonorepo},
		{"显式 polyrepo 即使有清单也以 layout 为准", Pipeline{Layout: LayoutPolyrepo, Manifest: "fastarch.yaml"}, LayoutPolyrepo},
		{"老数据有清单按 monorepo 推断", Pipeline{Manifest: "fastarch.yaml"}, LayoutMonorepo},
		{"老数据无清单按 polyrepo 推断", Pipeline{}, LayoutPolyrepo},
		{"空白 layout 也走推断", Pipeline{Layout: "  ", Manifest: "fastarch.yaml"}, LayoutMonorepo},
	}
	for _, c := range cases {
		if got := c.pipeline.EffectiveLayout(); got != c.want {
			t.Fatalf("%s: EffectiveLayout()=%q, want %q", c.name, got, c.want)
		}
	}
}