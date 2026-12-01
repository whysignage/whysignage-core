package db

import "testing"

func TestFlexBoolScanVariants(t *testing.T) {
	cases := []struct {
		name       string
		defaultVal bool
		src        any
		want       bool
		wantErr    bool
	}{
		{name: "nil uses default true", defaultVal: true, src: nil, want: true},
		{name: "nil uses default false", defaultVal: false, src: nil, want: false},
		{name: "postgres bool true", defaultVal: false, src: true, want: true},
		{name: "postgres bool false", defaultVal: true, src: false, want: false},
		{name: "sqlite int64 1", defaultVal: false, src: int64(1), want: true},
		{name: "sqlite int64 0", defaultVal: true, src: int64(0), want: false},
		{name: "string true", defaultVal: false, src: "true", want: true},
		{name: "string false", defaultVal: true, src: "false", want: false},
		{name: "bytes 1", defaultVal: false, src: []byte("1"), want: true},
		{name: "bytes 0", defaultVal: true, src: []byte("0"), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := flexBool{defaultVal: tc.defaultVal}
			err := fb.Scan(tc.src)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Scan(%T) err=%v wantErr=%v", tc.src, err, tc.wantErr)
			}
			if fb.val != tc.want {
				t.Fatalf("Scan(%T) got %v want %v", tc.src, fb.val, tc.want)
			}
		})
	}
}
