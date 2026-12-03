//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <OSLog/OSLog.h>
#include <errno.h>
#include <math.h>
#include <stdint.h>
#include <string.h>

#include "oslog_darwin.h"

static int32_t soptraz_oslog_error_status(NSError *error) {
    if (error == nil) {
        return SOPTRAZ_OSLOG_UNAVAILABLE;
    }
    if ([error.domain isEqualToString:NSPOSIXErrorDomain] &&
        (error.code == EACCES || error.code == EPERM)) {
        return SOPTRAZ_OSLOG_PERMISSION_DENIED;
    }
    return SOPTRAZ_OSLOG_UNAVAILABLE;
}

static BOOL soptraz_is_error_or_fault(id entry) {
    if (![entry isKindOfClass:[OSLogEntryLog class]]) {
        return NO;
    }
    OSLogEntryLog *logEntry = (OSLogEntryLog *)entry;
    return logEntry.level == OSLogEntryLogLevelError ||
           logEntry.level == OSLogEntryLogLevelFault;
}

int32_t soptraz_oslog_collect(
    int32_t window_hours,
    int32_t maximum,
    soptraz_oslog_entry *entries,
    int32_t *inspected,
    int32_t *returned,
    int32_t *truncated
) {
    if (window_hours < 1 || window_hours > 168 ||
        maximum < 1 || maximum > 500 ||
        entries == NULL || inspected == NULL ||
        returned == NULL || truncated == NULL) {
        return SOPTRAZ_OSLOG_UNAVAILABLE;
    }

    *inspected = 0;
    *returned = 0;
    *truncated = 0;

    @autoreleasepool {
        NSError *error = nil;
        OSLogStore *store = [OSLogStore localStoreAndReturnError:&error];
        if (store == nil) {
            return soptraz_oslog_error_status(error);
        }

        NSDate *startDate = [NSDate dateWithTimeIntervalSinceNow:
            -((NSTimeInterval)window_hours * 60.0 * 60.0)];
        OSLogPosition *position = [store positionWithDate:[NSDate date]];
        OSLogEnumerator *enumerator = [store entriesEnumeratorWithOptions:
            OSLogEnumeratorReverse
            position:position
            predicate:nil
            error:&error];
        if (enumerator == nil) {
            return soptraz_oslog_error_status(error);
        }

        int32_t scan_limit = maximum * 20;
        if (scan_limit < 1000) {
            scan_limit = 1000;
        }
        if (scan_limit > 20000) {
            scan_limit = 20000;
        }

        int32_t scanned = 0;
        int32_t count = 0;
        BOOL exhausted = NO;
        id entry = nil;
        while (scanned < scan_limit && (entry = [enumerator nextObject]) != nil) {
            if (![entry isKindOfClass:[OSLogEntry class]]) {
                continue;
            }
            OSLogEntry *baseEntry = (OSLogEntry *)entry;
            if ([baseEntry.date compare:startDate] == NSOrderedAscending) {
                exhausted = YES;
                break;
            }
            scanned++;

            if (!soptraz_is_error_or_fault(entry)) {
                continue;
            }
            if (count >= maximum) {
                *truncated = 1;
                break;
            }

            OSLogEntryLog *logEntry = (OSLogEntryLog *)entry;
            if (![logEntry conformsToProtocol:@protocol(OSLogEntryWithPayload)]) {
                continue;
            }
            id<OSLogEntryWithPayload> payload = (id<OSLogEntryWithPayload>)logEntry;
            NSString *subsystem = payload.subsystem ?: @"";
            NSString *category = payload.category ?: @"";
            NSTimeInterval timestamp = [logEntry.date timeIntervalSince1970];
            long double nanoseconds = (long double)timestamp * 1000000000.0L;
            if (!isfinite((double)nanoseconds) ||
                nanoseconds < (long double)INT64_MIN ||
                nanoseconds > (long double)INT64_MAX) {
                continue;
            }

            memset(&entries[count], 0, sizeof(entries[count]));
            const char *subsystem_utf8 = subsystem.UTF8String;
            const char *category_utf8 = category.UTF8String;
            if (subsystem_utf8 != NULL) {
                strlcpy(entries[count].subsystem, subsystem_utf8,
                        sizeof(entries[count].subsystem));
            }
            if (category_utf8 != NULL) {
                strlcpy(entries[count].category, category_utf8,
                        sizeof(entries[count].category));
            }
            entries[count].level = (int32_t)logEntry.level;
            entries[count].timestamp_ns = (int64_t)nanoseconds;
            count++;
        }

        if (entry == nil) {
            exhausted = YES;
        }
        if (!exhausted && scanned >= scan_limit) {
            id extra = [enumerator nextObject];
            if (extra != nil && [extra isKindOfClass:[OSLogEntry class]]) {
                OSLogEntry *baseExtra = (OSLogEntry *)extra;
                if ([baseExtra.date compare:startDate] != NSOrderedAscending) {
                    *truncated = 1;
                    scanned++;
                }
            }
        }
        *inspected = scanned;
        *returned = count;
        return SOPTRAZ_OSLOG_OK;
    }
}
