package auth

import (
	"testing"
	"time"
)

// ADM-2: argon2id holds 64 MiB per hash, so hashing waits for a free slot instead of running unbounded.
func TestPasswordHashingWaitsForAFreeSlot_ADM2(t *testing.T) {
	encoded, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	done := make(chan struct{})
	go func() {
		_, _ = VerifyPassword("wrong", encoded)
		_, _ = HashPassword("another")
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("hashing ran while every slot was taken")
	case <-time.After(300 * time.Millisecond):
	}
	for range cap(hashSlots) {
		<-hashSlots
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("hashing did not run after the slots were freed")
	}
}
