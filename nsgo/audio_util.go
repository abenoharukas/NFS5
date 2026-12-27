package main

import "time"

func yieldPause() {
	time.Sleep(2 * time.Millisecond)
}
