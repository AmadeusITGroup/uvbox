package main

import (
	"os"
	"time"

	"github.com/theckman/yacspin"
)

// Progress display is optional. Run the operation exactly once and keep its
// result even if the terminal cannot start or stop the spinner.
func withSpinner(message, failure string, run func() error) error {
	spinner, err := yacspin.New(yacspin.Config{
		Writer:          os.Stderr,
		Frequency:       50 * time.Millisecond,
		CharSet:         yacspin.CharSets[14],
		Suffix:          message,
		SuffixAutoColon: true,
		StopFailMessage: failure,
	})
	if err == nil {
		err = spinner.Start()
	}
	if err != nil {
		logger.Warn("Failed to start spinner", logger.Args("error", err))
		return run()
	}

	runErr := run()
	if runErr != nil {
		err = spinner.StopFail()
	} else {
		err = spinner.Stop()
	}
	if err != nil {
		logger.Warn("Failed to stop spinner", logger.Args("error", err))
	}

	return runErr
}
