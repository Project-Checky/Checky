package sdk

import (
	"os"
	"time"
)

// endWithParent exits when Checky is gone, for example after a kill. go-plugin does not notice that, and a thinker in an
// endless loop would keep running.
func endWithParent() {
	parent := os.Getppid()
	go func() {
		for range time.Tick(time.Second) {
			if os.Getppid() != parent {
				os.Exit(1)
			}
		}
	}()
}
