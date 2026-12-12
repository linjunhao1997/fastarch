package docker

import "testing"

func TestSplitImageRef(t *testing.T) {
	cases := []struct{ ref, name, tag string }{
		{"172.17.0.1:5000/fastarch/app:sha-abc1234", "172.17.0.1:5000/fastarch/app", "sha-abc1234"},
		{"airepo/fastarch:1", "airepo/fastarch", "1"},
		{"nginx", "nginx", ""},
		{"172.17.0.1:5000/app", "172.17.0.1:5000/app", ""},
	}
	for _, c := range cases {
		name, tag := SplitImageRef(c.ref)
		if name != c.name || tag != c.tag {
			t.Fatalf("SplitImageRef(%q)=(%q,%q)，期望 (%q,%q)", c.ref, name, tag, c.name, c.tag)
		}
	}
}
