// Run against the packaged plug-in without installing it or opening a real microphone.
#include <CoreAudio/AudioServerPlugIn.h>
#include <CoreFoundation/CFPlugInCOM.h>
#include <mach/mach_time.h>
#include <assert.h>
#include <stdio.h>
#include <string.h>

static AudioServerPlugInDriverRef driver;
static AudioServerPlugInHostInterface host;
static AudioObjectID device, input, output;

static void get(AudioObjectID obj, UInt32 sel, UInt32 scope, void *dst, UInt32 bytes) {
    AudioObjectPropertyAddress a = {sel, scope, kAudioObjectPropertyElementMain};
    UInt32 actual;
    assert((*driver)->HasProperty(driver, obj, 0, &a));
    assert(!(*driver)->GetPropertyDataSize(driver, obj, 0, &a, 0, NULL, &actual));
    assert(actual == bytes);
    assert(!(*driver)->GetPropertyData(driver, obj, 0, &a, 0, NULL, bytes, &actual, dst));
    assert(actual == bytes);
}

static void load(const char *path) {
    CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, strlen(path), true);
    CFPlugInRef plugin = CFPlugInCreate(NULL, url);
    assert(plugin);
    CFArrayRef factories = CFPlugInFindFactoriesForPlugInTypeInPlugIn(kAudioServerPlugInTypeUUID, plugin);
    assert(factories && CFArrayGetCount(factories) == 1);
    IUnknownVTbl **base = CFPlugInInstanceCreate(NULL, CFArrayGetValueAtIndex(factories, 0),
                                                 kAudioServerPlugInTypeUUID);
    assert(base);
    assert(!(*base)->QueryInterface(base, CFUUIDGetUUIDBytes(kAudioServerPlugInDriverInterfaceUUID),
                                    (void **)&driver));
    (*base)->Release(base);
    assert(!(*driver)->Initialize(driver, &host));
    get(kAudioObjectPlugInObject, kAudioPlugInPropertyDeviceList, kAudioObjectPropertyScopeGlobal,
        &device, sizeof(device));
    CFStringRef uid;
    get(device, kAudioDevicePropertyDeviceUID, kAudioObjectPropertyScopeGlobal, &uid, sizeof(uid));
    assert(CFEqual(uid, CFSTR("dev.anyremote.mic.device")));
    AudioObjectPropertyAddress resolve = {kAudioPlugInPropertyTranslateUIDToDevice, kAudioObjectPropertyScopeGlobal, 0};
    UInt32 size, id;
    assert(!(*driver)->GetPropertyData(driver, kAudioObjectPlugInObject, 0, &resolve, sizeof(uid),
                                       &uid, sizeof(id), &size, &id));
    assert(id == device);
    get(device, kAudioDevicePropertyStreams, kAudioObjectPropertyScopeInput, &input, sizeof(input));
    get(device, kAudioDevicePropertyStreams, kAudioObjectPropertyScopeOutput, &output, sizeof(output));
    UInt32 canSelect;
    get(device, kAudioDevicePropertyDeviceCanBeDefaultDevice, kAudioObjectPropertyScopeOutput,
        &canSelect, sizeof(canSelect));
    assert(!canSelect);
    AudioStreamBasicDescription format;
    get(input, kAudioStreamPropertyPhysicalFormat, kAudioObjectPropertyScopeGlobal, &format, sizeof(format));
    assert(format.mSampleRate == 48000 && format.mBytesPerFrame == 8);
    assert((*driver)->GetPropertyData(driver, input, 0,
        &(AudioObjectPropertyAddress){kAudioStreamPropertyPhysicalFormat, kAudioObjectPropertyScopeGlobal, 0},
        0, NULL, 1, &size, &id) == kAudioHardwareBadPropertySizeError);
}

static void transfer(UInt32 client, UInt32 frame, UInt32 count, float *buffer) {
    AudioServerPlugInIOCycleInfo cycle = {0};
    cycle.mInputTime.mSampleTime = cycle.mOutputTime.mSampleTime = frame;
    UInt32 op = client == 1 ? kAudioServerPlugInIOOperationWriteMix : kAudioServerPlugInIOOperationReadInput;
    assert(!(*driver)->DoIOOperation(driver, device, client == 1 ? output : input, client,
                                     op, count, &cycle, buffer, NULL));
}

int main(int argc, char **argv) {
    assert(argc == 2);
    load(argv[1]);
    for (int i = 1; i <= 4; ++i) assert(!(*driver)->StartIO(driver, device, i));
    Float64 sample;
    UInt64 time, seed;
    assert(!(*driver)->GetZeroTimeStamp(driver, device, 1, &sample, &time, &seed));
    assert(time <= mach_absolute_time() && sample >= 0 && seed);
    enum { Frames = 749 };
    float block[Frames * 2], result[Frames * 2], silence[Frames * 2] = {0};
    for (int i = 0; i < Frames; ++i) block[2*i] = block[2*i+1] = (float)i / Frames;
    UInt32 start = 16384 - 200;
    transfer(1, start, Frames, block);
    for (int i = 2; i <= 4; ++i) {
        transfer(i, start, 231, result);
        transfer(i, start + 231, Frames - 231, result + 462);
        assert(!memcmp(block, result, sizeof(block)));
    }
    transfer(2, start + 16384, Frames, result);
    assert(!memcmp(silence, result, sizeof(result)));
    for (int i = 1; i <= 4; ++i) assert(!(*driver)->StopIO(driver, device, i));
    assert(!(*driver)->StartIO(driver, device, 2));
    transfer(2, start, Frames, result);
    assert(!memcmp(silence, result, sizeof(result)));
    assert(!(*driver)->StopIO(driver, device, 2));
    (*driver)->Release(driver);
    puts("AnyRemote Mic PASS: discovery, UID, format, clock, three readers, wrap, silence, restart");
}
