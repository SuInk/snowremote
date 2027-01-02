// After make build-app-libs, run from the repository root:
// clang -framework AppKit scripts/test-darwin-pool.m resources/darwin-arm64/libanyremote_darwin.dylib -o /tmp/test-pool && /tmp/test-pool
// Use darwin-amd64 on an Intel Mac.
#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#include <pthread.h>

extern char *ar_list_windows_json(void);
extern int32_t ar_skydive_available(void);
extern void *ar_read_clipboard_image(int64_t, int64_t *, int64_t *);
extern void ar_free_buffer(void *);

// A temporary created inside NSWorkspace must die before the bridge
// returns, even on a worker without an AppKit event loop. Avoid relying on
// process churn or the allocator returning memory to macOS.
static _Thread_local int pending;
static _Thread_local int calls;

@interface PollTemporary : NSObject
@end
@implementation PollTemporary
- (void)dealloc {
    pending--;
    [super dealloc];
}
@end

static void trackTemporary(void) {
    calls++;
    pending++;
    [[[PollTemporary alloc] init] autorelease];
}

static NSArray *emptyApplications(id self, SEL selector) {
    trackTemporary();
    return @[];
}

static NSURL *missingApplication(id self, SEL selector, NSString *bundleID) {
    trackTemporary();
    return nil;
}

// Only expose synthetic TIFF data. The real clipboard is never queried.
@interface TestPasteboard : NSObject
@end
static TestPasteboard *board;
static NSData *tiff;
@implementation TestPasteboard
- (NSInteger)changeCount { return 42; }
- (NSData *)dataForType:(NSString *)type {
    if (![type isEqualToString:NSPasteboardTypeTIFF]) return nil;
    trackTemporary();
    return tiff;
}
@end

static id testBoard(id self, SEL selector) { return board; }

static void *pollHost(void *unused) {
    @autoreleasepool {
        for (int i = 0; i < 10; i++) {
            int before = calls;
            char *json = ar_list_windows_json();
            if (!json || json[0] != '[' || calls == before || pending != 0) {
                fprintf(stderr, "poll %d: calls=%d pending=%d\n", i, calls, pending);
                exit(1);
            }
            ar_free_buffer(json);
            before = calls;
            int64_t change = 0, length = 0;
            unsigned char *png = ar_read_clipboard_image(0, &change, &length);
            if (!png || change != 42 || length < 8 || memcmp(png, "\x89PNG\r\n\x1a\n", 8) ||
                calls == before || pending != 0) {
                fprintf(stderr, "clipboard %d: calls=%d pending=%d\n", i, calls, pending);
                exit(1);
            }
            ar_free_buffer(png);
            if (@available(macOS 26, *)) {
                before = calls;
                if (ar_skydive_available() != 0 || calls == before || pending != 0) {
                    fprintf(stderr, "availability %d: calls=%d pending=%d\n", i, calls, pending);
                    exit(1);
                }
            }
        }
    }
    return NULL;
}

int main(void) {
    @autoreleasepool {
        [NSWorkspace sharedWorkspace];
        Method method = class_getInstanceMethod([NSWorkspace class], @selector(runningApplications));
        IMP original = method_setImplementation(method, (IMP)emptyApplications);
        Method lookup = class_getInstanceMethod([NSWorkspace class], @selector(URLForApplicationWithBundleIdentifier:));
        IMP originalLookup = method_setImplementation(lookup, (IMP)missingApplication);
        NSBitmapImageRep *image = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
            pixelsWide:8 pixelsHigh:8 bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO
            colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:32];
        memset(image.bitmapData, 127, image.bytesPerRow * image.pixelsHigh);
        tiff = [image.TIFFRepresentation copy];
        [image release];
        board = [TestPasteboard new];
        Method general = class_getClassMethod([NSPasteboard class], @selector(generalPasteboard));
        IMP originalBoard = method_setImplementation(general, (IMP)testBoard);
        pthread_t worker;
        if (pthread_create(&worker, NULL, pollHost, NULL) || pthread_join(worker, NULL)) return 1;
        method_setImplementation(general, originalBoard);
        [board release];
        [tiff release];
        method_setImplementation(lookup, originalLookup);
        method_setImplementation(method, original);
    }
    return 0;
}
