package phrasestream

import "io"

// Mask writes [MASKED] to the provided writer.
func Mask(w io.Writer, _ string, _ []byte) error {
	_, err := w.Write([]byte("[MASKED]"))
	return err
}

// StopCRLF returns true on a line feed (LF) or carriage return (CR).
func StopCRLF(b byte) bool {
	return b == '\n' || b == '\r'
}
