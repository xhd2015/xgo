package edit

import (
	"testing"
)

func TestBufferBytesAndString(t *testing.T) {
	tests := []struct {
		name string
		src  string
		ops  func(b *Buffer)
		want string
	}{
		{
			name: "no edits",
			src:  "hello world",
			ops:  func(b *Buffer) {},
			want: "hello world",
		},
		{
			name: "insert",
			src:  "hello world",
			ops: func(b *Buffer) {
				b.Insert(5, ",")
			},
			want: "hello, world",
		},
		{
			name: "replace and delete",
			src:  "hello world",
			ops: func(b *Buffer) {
				b.Replace(0, 5, "HELLO")
				b.Delete(6, 11)
			},
			want: "HELLO ",
		},
		{
			name: "insert before replace at same position",
			src:  "abcdef",
			ops: func(b *Buffer) {
				b.Replace(2, 4, "XY")
				b.Insert(2, "12")
			},
			want: "ab12XYef",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBuffer([]byte(tt.src))
			tt.ops(b)
			if got := string(b.Bytes()); got != tt.want {
				t.Fatalf("Bytes() = %q, want %q", got, tt.want)
			}
			b = NewBuffer([]byte(tt.src))
			tt.ops(b)
			if got := b.String(); got != tt.want {
				t.Fatalf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBufferOverlappingEditsPanic(t *testing.T) {
	for _, call := range []string{"Bytes", "String"} {
		t.Run(call, func(t *testing.T) {
			b := NewBuffer([]byte("abcdef"))
			b.Replace(0, 3, "x")
			b.Replace(2, 4, "y")
			defer func() {
				if recover() == nil {
					t.Fatalf("%s(): expected panic for overlapping edits", call)
				}
			}()
			if call == "Bytes" {
				b.Bytes()
			} else {
				b.String()
			}
		})
	}
}
