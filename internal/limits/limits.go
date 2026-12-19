// Package limits contains small shared size and resource bounds.
// It deliberately has no dependencies so leaf modules can reuse the limits
// without importing the heavier contract validator package.
package limits

const MaxDocumentBytes = 1 << 20
