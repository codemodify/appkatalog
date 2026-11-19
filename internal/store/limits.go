package store

import "goframework.io/resilience"

// Rate limits (the owner, 2026-11-19): per address on the whole API, per
// publisher on what a publisher signs, each a resilience.KeyedLimiter (a
// bucket for each key; goframework R337).

// The most buckets kept: past them the one used longest ago makes room.
const (
	keptAddresses  = 100_000
	keptPublishers = 10_000
)

func perAddress(config Config) *resilience.KeyedLimiter {
	return resilience.NewKeyedLimiter(config.AddressRate, config.AddressBurst, keptAddresses)
}

func perPublisher(config Config) *resilience.KeyedLimiter {
	return resilience.NewKeyedLimiter(config.PublisherRate, config.PublisherBurst, keptPublishers)
}
