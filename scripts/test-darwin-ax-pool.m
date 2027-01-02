// Run on a Mac with Accessibility access after make build-app-libs:
// clang -framework AppKit -framework ApplicationServices scripts/test-darwin-ax-pool.m resources/darwin-arm64/libanyremote_darwin.dylib -o /tmp/test-ax-pool && /tmp/test-ax-pool
// Use darwin-amd64 on Intel. Only the test process's own window is queried.
#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <objc/runtime.h>
#include <pthread.h>
#include <unistd.h>

extern int32_t ar_ai_status(uint32_t);
extern int32_t ar_typing_target(uint32_t);
extern int32_t ar_focused_text_input(uint32_t, double, double);

static uint32_t windowID;
static _Thread_local int calls, pending;
static IMP original;

@interface AXTemporary : NSObject
@end
@implementation AXTemporary
- (void)dealloc {
    pending--;
    [super dealloc];
}
@end

static NSRunningApplication *lookup(id self, SEL cmd, pid_t pid) {
    if (pid == getpid() && !pthread_main_np()) {
        calls++;
        pending++;
        [[[AXTemporary alloc] init] autorelease];
    }
    return ((NSRunningApplication *(*)(id, SEL, pid_t))original)(self, cmd, pid);
}

static void check(const char *name) {
    if (calls == 0 || pending != 0) {
        fprintf(stderr, "%s: calls=%d pending=%d\n", name, calls, pending);
        exit(1);
    }
    calls = 0;
}

static void *pollWindow(void *unused) {
    // A single outer pool models a long-lived Go thread. Each bridge call
    // must drain its own temporaries, including on an early return.
    @autoreleasepool {
        ar_ai_status(windowID);
        check("ai_status");
        ar_typing_target(windowID);
        check("typing_target");
        ar_focused_text_input(windowID, 0.5, 0.5);
        check("focused_text_input");
    }
    exit(0);
}

int main(void) {
    @autoreleasepool {
        if (!AXIsProcessTrusted()) {
            fprintf(stderr, "SKIP: Accessibility unavailable\n");
            return 77;
        }
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
        [NSApp finishLaunching];
        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(-5000, -5000, 320, 200)
            styleMask:NSWindowStyleMaskTitled backing:NSBackingStoreBuffered defer:NO];
        [window orderBack:nil];
        windowID = (uint32_t)window.windowNumber;
        Method method = class_getClassMethod([NSRunningApplication class], @selector(runningApplicationWithProcessIdentifier:));
        original = method_setImplementation(method, (IMP)lookup);
        pthread_t worker;
        if (pthread_create(&worker, NULL, pollWindow, NULL)) return 1;
        [NSApp run];
    }
    return 1;
}
