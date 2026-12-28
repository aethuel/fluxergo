package listeners

import "time"

// patience is for what a handler does before it waits for something the first time.
const patience = 5 * time.Millisecond

// Call runs a handler and returns when it is done, or a moment later if it waits for something. So handlers begin in order, but
// nobody holds up the others, as with await in JavaScript.
func Call(handler func()) {
	steps := make(chan struct{}, 2)
	go func() {
		defer func() { steps <- struct{}{} }()
		steps <- struct{}{} // otherwise a later one could begin first
		handler()
	}()
	<-steps
	select { // most of them are quick and need no timer
	case <-steps:
		return
	default:
	}
	t := time.NewTimer(patience / 2)
	defer t.Stop()
	for range 2 { // twice, because the whole program may have stood still in the meantime
		select {
		case <-steps:
			return
		case <-t.C:
			t.Reset(patience / 2)
		}
	}
}
