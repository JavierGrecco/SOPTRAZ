// Package trustedtime defines a platform-independent contract for time
// evidence. It performs no I/O and does not establish trust on its own.
//
// Evidence intervals describe the source's uncertainty at an explicit
// observation point. Providers that feed security-sensitive FreshBatch
// consumers must implement TimedTrustedTimeBatchProvider and report the
// suspend-aware monotonic instant through which those intervals were projected.
// FreshBatch adds only elapsed time after that point; protocol acquisition
// latency must already be included by the provider and must never be counted
// again by the consumer. Untimed evidence remains usable for direct policy or
// diagnostic workflows but cannot be promoted to a fresh TUF time token.
package trustedtime
