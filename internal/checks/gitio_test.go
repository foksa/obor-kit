package checks

import "testing"

// TestExecutableBinary is the magic table: a file a lane commit leaves out as an executable binary starts with a
// Mach-O (thin or fat, either byte order), ELF or PE magic; a text file, and a file too short to tell, do not.
func TestExecutableBinary(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		b    []byte
		want bool
	}{
		{"ELF", []byte("\x7fELF\x02\x01\x01\x00"), true},
		{"Mach-O 64 little endian", []byte{0xcf, 0xfa, 0xed, 0xfe}, true},
		{"Mach-O 32 big endian", []byte{0xfe, 0xed, 0xfa, 0xce}, true},
		{"Mach-O fat", []byte{0xca, 0xfe, 0xba, 0xbe}, true},
		{"PE", []byte("MZ\x90\x00"), true},
		{"text", []byte("notes"), false},
		{"too short to tell", []byte{0x7f, 'E', 'L'}, false},
	} {
		if got := executableBinary(c.b); got != c.want {
			t.Errorf("%s: executableBinary(%q) = %v; want %v", c.name, c.b, got, c.want)
		}
	}
}
