package lock

import "os"

func writeBytes(path string, body []byte) error {
	return os.WriteFile(path, body, 0o644)
}
