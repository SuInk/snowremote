// AnyRemote Mic. Only the Core Audio ABI and the local loopback live in
// the audio server. Networking, authentication and capture stay in the app.
#include <CoreAudio/AudioServerPlugIn.h>
#include <CoreFoundation/CFPlugInCOM.h>
#include <mach/mach_time.h>
#include <stdatomic.h>
#include <string.h>

enum { Plugin = kAudioObjectPlugInObject, Device, Input, Output };
enum { Rate = 48000, Period = 512, Capacity = 16384 };
#define DEVICE_UID CFSTR("dev.anyremote.mic.device")
typedef AudioServerPlugInDriverRef Driver;
typedef const AudioObjectPropertyAddress *Address;
typedef const AudioServerPlugInIOCycleInfo *Cycle;
static AudioServerPlugInDriverInterface *interface;
static atomic_uint refs, users;
static atomic_bool inputOn = true, outputOn = true;
static AudioServerPlugInHostRef host;
static UInt64 origin;
static double ticksPerPeriod;

// One writer, non-destructive reads. The upper bits tag each slot with
// its absolute lap so silence replaces gaps, even when the writer exits.
_Static_assert(ATOMIC_LLONG_LOCK_FREE == 2, "realtime I/O requires lock-free slots");
static _Atomic UInt64 ring[Capacity];

static ULONG retain(void *p) { return ++refs; }
static ULONG release(void *p) { return --refs; }
static HRESULT query(void *p, REFIID iid, LPVOID *out) {
    if (!out) return E_POINTER;
    *out = NULL;
    CFUUIDRef id = CFUUIDCreateFromUUIDBytes(NULL, iid);
    bool ok = CFEqual(id, IUnknownUUID) || CFEqual(id, kAudioServerPlugInDriverInterfaceUUID);
    CFRelease(id);
    if (!ok) return E_NOINTERFACE;
    retain(p);
    *out = &interface;
    return S_OK;
}

__attribute__((visibility("default")))
void *AnyRemoteMicCreate(CFAllocatorRef allocator, CFUUIDRef type) {
    if (!type || !CFEqual(type, kAudioServerPlugInTypeUUID)) return NULL;
    retain(&interface);
    return &interface;
}

static OSStatus initialize(Driver d, AudioServerPlugInHostRef h) {
    mach_timebase_info_data_t timebase;
    mach_timebase_info(&timebase);
    ticksPerPeriod = (1e9 * timebase.denom / timebase.numer) * Period / Rate;
    origin = mach_absolute_time();
    host = h;
    return noErr;
}

static OSStatus create(Driver d, CFDictionaryRef desc, const AudioServerPlugInClientInfo *info,
                       AudioObjectID *out) { return kAudioHardwareUnsupportedOperationError; }
static OSStatus destroy(Driver d, AudioObjectID obj) { return kAudioHardwareUnsupportedOperationError; }
static OSStatus client(Driver d, AudioObjectID obj, const AudioServerPlugInClientInfo *info) {
    return obj == Device ? noErr : kAudioHardwareBadDeviceError;
}
static OSStatus configure(Driver d, AudioObjectID obj, UInt64 action, void *info) {
    return kAudioHardwareUnsupportedOperationError;
}

// Size, presence and value queries use the same property table. All strings
// are constant CFStrings. Audio object lists allow a partial read.
static OSStatus property(AudioObjectID obj, Address a, UInt32 qlen, const void *q,
                         UInt32 cap, UInt32 *size, void *dst) {
    if (!a || !size) return kAudioHardwareIllegalOperationError;
    if (obj < Plugin || obj > Output) return kAudioHardwareBadObjectError;
    if (a->mElement != kAudioObjectPropertyElementMain) return kAudioHardwareUnknownPropertyError;
    const UInt32 sel = a->mSelector, scope = a->mScope;
    UInt32 value = 0, list[2] = {Input, Output}, count = 0;
    CFStringRef str = NULL;
    Float64 rate = Rate;
    const AudioStreamRangedDescription desc = {
        .mFormat = {Rate, kAudioFormatLinearPCM, kAudioFormatFlagsNativeFloatPacked, 8, 1, 8, 2, 32, 0},
        .mSampleRateRange = {Rate, Rate}
    };
    const void *data = &value;
    UInt32 bytes = sizeof(value);
    switch (sel) {
    case kAudioObjectPropertyBaseClass: value = kAudioObjectClassID; break;
    case kAudioObjectPropertyClass:
        value = obj == Plugin ? kAudioPlugInClassID : obj == Device ? kAudioDeviceClassID : kAudioStreamClassID;
        break;
    case kAudioObjectPropertyOwner:
        value = obj == Plugin ? kAudioObjectUnknown : obj == Device ? Plugin : Device;
        break;
    case kAudioObjectPropertyManufacturer: str = CFSTR("AnyRemote"); break;
    case kAudioObjectPropertyName: str = CFSTR("AnyRemote Mic"); break;
    case kAudioObjectPropertyOwnedObjects:
        if (obj == Plugin) { list[0] = Device; count = 1; }
        if (obj == Device) goto streams;
        goto objects;
    default:
        if (obj == Plugin) {
            switch (sel) {
            case kAudioPlugInPropertyBundleID: str = CFSTR("dev.anyremote.mic"); break;
            case kAudioPlugInPropertyResourceBundle: str = CFSTR(""); break;
            case kAudioPlugInPropertyDeviceList: list[0] = Device; count = 1; goto objects;
            case kAudioPlugInPropertyBoxList:
            case kAudioPlugInPropertyClockDeviceList: goto objects;
            case kAudioPlugInPropertyTranslateUIDToDevice:
                if (dst) {
                    if (!q || qlen != sizeof(CFStringRef)) return kAudioHardwareBadPropertySizeError;
                    CFStringRef uid;
                    memcpy(&uid, q, sizeof(uid));
                    value = uid && CFEqual(uid, DEVICE_UID) ? Device : kAudioObjectUnknown;
                }
                break;
            default: return kAudioHardwareUnknownPropertyError;
            }
        } else if (obj == Device) {
            switch (sel) {
            case kAudioDevicePropertyDeviceUID: str = DEVICE_UID; break;
            case kAudioDevicePropertyModelUID: str = CFSTR("dev.anyremote.mic.model"); break;
            case kAudioDevicePropertyTransportType: value = kAudioDeviceTransportTypeVirtual; break;
            case kAudioDevicePropertyRelatedDevices: list[0] = Device; count = 1; goto objects;
            case kAudioDevicePropertyClockDomain:
            case kAudioDevicePropertyDeviceCanBeDefaultSystemDevice:
            case kAudioDevicePropertyIsHidden:
            case kAudioDevicePropertyLatency:
            case kAudioDevicePropertySafetyOffset: break;
            case kAudioDevicePropertyClockAlgorithm: value = kAudioDeviceClockAlgorithmRaw; break;
            case kAudioDevicePropertyClockIsStable:
            case kAudioDevicePropertyDeviceIsAlive: value = 1; break;
            case kAudioDevicePropertyDeviceIsRunning: value = users != 0; break;
            case kAudioDevicePropertyDeviceCanBeDefaultDevice:
                value = scope == kAudioObjectPropertyScopeInput; break;
            case kAudioDevicePropertyZeroTimeStampPeriod: value = Period; break;
            case kAudioObjectPropertyControlList: goto objects;
            case kAudioDevicePropertyStreams:
            streams:
                if (scope == kAudioObjectPropertyScopeGlobal) count = 2;
                if (scope == kAudioObjectPropertyScopeInput) count = 1;
                if (scope == kAudioObjectPropertyScopeOutput) { count = 1; list[0] = Output; }
                goto objects;
            case kAudioDevicePropertyNominalSampleRate: data = &rate; bytes = sizeof(rate); break;
            case kAudioDevicePropertyAvailableNominalSampleRates:
                data = &desc.mSampleRateRange; bytes = sizeof(desc.mSampleRateRange); break;
            case kAudioDevicePropertyPreferredChannelsForStereo:
                list[0] = 1; list[1] = 2; data = list; bytes = sizeof(list); break;
            default: return kAudioHardwareUnknownPropertyError;
            }
        } else {
            switch (sel) {
            case kAudioStreamPropertyDirection: value = obj == Input; break;
            case kAudioStreamPropertyIsActive: value = obj == Input ? inputOn : outputOn; break;
            case kAudioStreamPropertyTerminalType:
                value = obj == Input ? kAudioStreamTerminalTypeMicrophone : kAudioStreamTerminalTypeSpeaker;
                break;
            case kAudioStreamPropertyStartingChannel: value = 1; break;
            case kAudioStreamPropertyLatency: break;
            case kAudioStreamPropertyVirtualFormat:
            case kAudioStreamPropertyPhysicalFormat:
                data = &desc.mFormat; bytes = sizeof(desc.mFormat); break;
            case kAudioStreamPropertyAvailableVirtualFormats:
            case kAudioStreamPropertyAvailablePhysicalFormats:
                data = &desc; bytes = sizeof(desc); break;
            default: return kAudioHardwareUnknownPropertyError;
            }
        }
    }
    if (str) { data = &str; bytes = sizeof(str); }
    goto copy;
objects:
    if (dst && count > cap / sizeof(UInt32)) count = cap / sizeof(UInt32);
    data = list;
    bytes = count * sizeof(UInt32);
copy:
    if (dst && cap < bytes) return kAudioHardwareBadPropertySizeError;
    if (dst && bytes) memcpy(dst, data, bytes);
    *size = bytes;
    return noErr;
}

static OSStatus getSize(Driver d, AudioObjectID obj, pid_t pid, Address a, UInt32 n,
                        const void *q, UInt32 *size) {
    return property(obj, a, n, q, 0, size, NULL);
}
static Boolean has(Driver d, AudioObjectID obj, pid_t pid, Address a) {
    UInt32 size;
    return getSize(d, obj, pid, a, 0, NULL, &size) == noErr;
}
static OSStatus writable(Driver d, AudioObjectID obj, pid_t pid, Address a, Boolean *out) {
    if (!out) return kAudioHardwareIllegalOperationError;
    if (!has(d, obj, pid, a)) return kAudioHardwareUnknownPropertyError;
    *out = a->mSelector == kAudioStreamPropertyIsActive;
    return noErr;
}
static OSStatus get(Driver d, AudioObjectID obj, pid_t pid, Address a, UInt32 n,
                    const void *q, UInt32 cap, UInt32 *size, void *dst) {
    if (!dst && cap) return kAudioHardwareIllegalOperationError;
    return property(obj, a, n, q, cap, size, dst);
}
static OSStatus set(Driver d, AudioObjectID obj, pid_t pid, Address a, UInt32 n,
                    const void *q, UInt32 size, const void *src) {
    Boolean canSet;
    OSStatus status = writable(d, obj, pid, a, &canSet);
    if (status) return status;
    if (!canSet) return kAudioHardwareIllegalOperationError;
    UInt32 value;
    if (!src || size != sizeof(value)) return kAudioHardwareBadPropertySizeError;
    memcpy(&value, src, sizeof(value));
    atomic_bool *flag = obj == Input ? &inputOn : &outputOn;
    if (atomic_exchange(flag, value != 0) != (value != 0))
        host->PropertiesChanged(host, obj, 1, a);
    return noErr;
}

static void clearRing(void) {
    for (unsigned i = 0; i < Capacity; ++i) atomic_store_explicit(&ring[i], 0, memory_order_relaxed);
}
static OSStatus start(Driver d, AudioObjectID dev, UInt32 clientID) {
    if (dev != Device) return kAudioHardwareBadDeviceError;
    if (atomic_fetch_add(&users, 1) == 0) clearRing();
    return noErr;
}
static OSStatus stop(Driver d, AudioObjectID dev, UInt32 clientID) {
    if (dev != Device) return kAudioHardwareBadDeviceError;
    unsigned old = users;
    do {
        if (!old) return kAudioHardwareIllegalOperationError;
    } while (!atomic_compare_exchange_weak(&users, &old, old - 1));
    if (old == 1) clearRing();
    return noErr;
}

// A continuous sample clock keeps readers and the writer on the same timeline,
// even if they start independently or call back with different block sizes.
static OSStatus timestamp(Driver d, AudioObjectID dev, UInt32 clientID, Float64 *sample,
                          UInt64 *time, UInt64 *seed) {
    if (dev != Device) return kAudioHardwareBadDeviceError;
    UInt64 periods = (mach_absolute_time() - origin) / ticksPerPeriod;
    *sample = periods * Period;
    *time = origin + (UInt64)(periods * ticksPerPeriod);
    *seed = 1;
    return noErr;
}
static OSStatus will(Driver d, AudioObjectID dev, UInt32 clientID, UInt32 op,
                     Boolean *perform, Boolean *inPlace) {
    if (dev != Device) return kAudioHardwareBadDeviceError;
    *perform = op == kAudioServerPlugInIOOperationReadInput || op == kAudioServerPlugInIOOperationWriteMix;
    *inPlace = true;
    return noErr;
}
static OSStatus boundary(Driver d, AudioObjectID dev, UInt32 clientID, UInt32 op,
                         UInt32 frames, Cycle cycle) {
    return dev == Device ? noErr : kAudioHardwareBadDeviceError;
}
static OSStatus transfer(Driver d, AudioObjectID dev, AudioObjectID stream, UInt32 clientID,
                         UInt32 op, UInt32 frames, Cycle cycle, void *main, void *secondary) {
    if (dev != Device) return kAudioHardwareBadDeviceError;
    bool writing = op == kAudioServerPlugInIOOperationWriteMix;
    if (!writing && op != kAudioServerPlugInIOOperationReadInput) return kAudioHardwareUnsupportedOperationError;
    if (stream != (writing ? Output : Input)) return kAudioHardwareBadObjectError;
    if (!cycle || !main || frames > Capacity) return kAudioHardwareIllegalOperationError;
    Float32 *samples = main;
    const bool active = writing ? outputOn : inputOn;
    const Float64 startTime = writing ? cycle->mOutputTime.mSampleTime : cycle->mInputTime.mSampleTime;
    if (!(startTime >= -Capacity && startTime < 0x1p52)) return kAudioHardwareIllegalOperationError;
    SInt64 frame = (SInt64)startTime;
    for (UInt32 i = 0; i < frames; i++, frame++) {
        // The app supplies the same mono sample on both stereo channels.
        _Atomic UInt64 *slot = &ring[(UInt64)frame % Capacity];
        UInt64 tag = ((UInt64)frame / Capacity + 1) << 32;
        UInt32 bits = 0;
        if (writing) {
            if (active) memcpy(&bits, &samples[2*i], sizeof(bits));
            atomic_store_explicit(slot, tag | bits, memory_order_relaxed);
        } else {
            UInt64 packed = atomic_load_explicit(slot, memory_order_relaxed);
            if (active && (packed >> 32) == (tag >> 32)) bits = (UInt32)packed;
            memcpy(&samples[2*i], &bits, sizeof(bits));
            memcpy(&samples[2*i+1], &bits, sizeof(bits));
        }
    }
    return noErr;
}

static AudioServerPlugInDriverInterface callbacks = {
    .QueryInterface = query, .AddRef = retain, .Release = release,
    .Initialize = initialize, .CreateDevice = create, .DestroyDevice = destroy,
    .AddDeviceClient = client, .RemoveDeviceClient = client,
    .PerformDeviceConfigurationChange = configure, .AbortDeviceConfigurationChange = configure,
    .HasProperty = has, .IsPropertySettable = writable, .GetPropertyDataSize = getSize,
    .GetPropertyData = get, .SetPropertyData = set,
    .StartIO = start, .StopIO = stop, .GetZeroTimeStamp = timestamp,
    .WillDoIOOperation = will, .BeginIOOperation = boundary, .DoIOOperation = transfer,
    .EndIOOperation = boundary
};
static AudioServerPlugInDriverInterface *interface = &callbacks;
