package app_test

import (
	"bytes"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
)

func TestInterruptedError(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      app.InterruptedError
		wantCode int
		wantMsg  string
	}{
		{
			name:     "ctrl-c with a check command",
			err:      app.InterruptedError{StillRunning: app.StillRunning{What: "Snapshot y is still being created", Check: "rumpty vm snapshot ls x"}, Signal: os.Interrupt},
			wantCode: 130,
			wantMsg:  "Stopped waiting. Snapshot y is still being created.\nCheck with: rumpty vm snapshot ls x\n",
		},
		{
			name:     "sigterm",
			err:      app.InterruptedError{StillRunning: app.StillRunning{What: "Database db is still resizing", Check: "rumpty db info db"}, Signal: syscall.SIGTERM},
			wantCode: 143,
			wantMsg:  "Stopped waiting. Database db is still resizing.\nCheck with: rumpty db info db\n",
		},
		{
			name:     "no check command",
			err:      app.InterruptedError{StillRunning: app.StillRunning{What: "The work is still running"}},
			wantCode: 130,
			wantMsg:  "Stopped waiting. The work is still running.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			tc.err.Print(&buf)
			assert.Equal(t, tc.wantMsg, buf.String())
			assert.Equal(t, tc.wantCode, tc.err.ExitCode())
			assert.Equal(t, "stopped waiting: "+tc.err.What, tc.err.Error())
		})
	}
}
