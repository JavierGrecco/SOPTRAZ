#ifndef SOPTRAZ_OSLOG_DARWIN_H
#define SOPTRAZ_OSLOG_DARWIN_H

#include <stdint.h>

enum {
    SOPTRAZ_OSLOG_OK = 0,
    SOPTRAZ_OSLOG_UNAVAILABLE = 1,
    SOPTRAZ_OSLOG_PERMISSION_DENIED = 2
};

typedef struct {
    char subsystem[256];
    char category[128];
    int32_t level;
    int64_t timestamp_ns;
} soptraz_oslog_entry;

int32_t soptraz_oslog_collect(
    int32_t window_hours,
    int32_t maximum,
    soptraz_oslog_entry *entries,
    int32_t *inspected,
    int32_t *returned,
    int32_t *truncated
);

#endif
