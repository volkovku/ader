package translation

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

func curlGoogleRequest(ctx context.Context, endpoint, text string) (int, []byte, error) {
	processCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Keep the passage off the command line. The first flag disables curlrc,
	// so local configuration cannot enable redirects or retries.
	cmd := exec.CommandContext(processCtx, "curl", "--disable", "--silent",
		"--proto", "=https", "--max-time", "15",
		"--max-filesize", strconv.Itoa(maxGoogleResponse), "--data-urlencode", "q@-",
		"--write-out", "\\n%{http_code}", endpoint)
	cmd.Stdin = strings.NewReader(text)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, nil, err
	}
	if err := cmd.Start(); err != nil {
		return 0, nil, err
	}

	// Older curl versions can enforce --max-filesize only for a known length.
	// Limit stdout independently, reserving room for the newline and status.
	const statusBytes = 4
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxGoogleResponse+statusBytes+1))
	overflow := len(data) > maxGoogleResponse+statusBytes
	if overflow || readErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	if overflow {
		return 0, nil, errors.New("response exceeded the size limit")
	}
	if readErr != nil {
		return 0, nil, readErr
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			switch exitErr.ExitCode() {
			case 28: // Transfer timed out.
				return 0, nil, context.DeadlineExceeded
			case 63: // --max-filesize rejected the download.
				return 0, nil, errors.New("response exceeded the size limit")
			}
		}
		return 0, nil, waitErr
	}

	boundary := len(data) - statusBytes
	if boundary < 0 || data[boundary] != '\n' {
		return 0, nil, errors.New("response has no HTTP status")
	}
	status, err := strconv.Atoi(string(data[boundary+1:]))
	if err != nil || status < 100 || status > 599 {
		return 0, nil, errors.New("response has an invalid HTTP status")
	}
	return status, data[:boundary], nil
}
