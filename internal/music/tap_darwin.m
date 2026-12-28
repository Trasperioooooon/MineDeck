//go:build darwin && cgo

#import "tap_darwin.h"
#import <AppKit/AppKit.h>
#import <CoreAudio/AudioHardwareTapping.h>
#import <CoreAudio/CATapDescription.h>

#if __MAC_OS_X_VERSION_MAX_ALLOWED < 260000
// 旧 SDK 没有这个声明。只在 macOS 26 及以上调用公开的 setter。
@interface CATapDescription (MDProcessRestore)
- (void)setProcessRestoreEnabled:(BOOL)enabled API_AVAILABLE(macos(26.0));
@end
#endif

int MDTapVersion(uint32_t *version) {
    @autoreleasepool {
        if (@available(macOS 14.2, *)) {
            NSOperatingSystemVersion v = NSProcessInfo.processInfo.operatingSystemVersion;
            version[0] = (uint32_t)v.majorVersion;
            version[1] = (uint32_t)v.minorVersion;
            version[2] = (uint32_t)v.patchVersion;
            return 1;
        }
        return 0;
    }
}

char *MDProgramName(int pid) {
    @autoreleasepool {
        NSString *name = [NSRunningApplication runningApplicationWithProcessIdentifier:pid].localizedName;
        return name.length ? strdup(name.UTF8String) : NULL;
    }
}

static AudioObjectPropertyAddress address(AudioObjectPropertySelector selector, AudioObjectPropertyScope scope) {
    return (AudioObjectPropertyAddress){selector, scope, kAudioObjectPropertyElementMain};
}

static OSStatus get(AudioObjectID id, AudioObjectPropertySelector selector, void *value, UInt32 size) {
    AudioObjectPropertyAddress a = address(selector, kAudioObjectPropertyScopeGlobal);
    UInt32 n = size;
    OSStatus status = AudioObjectGetPropertyData(id, &a, 0, NULL, &n, value);
    if (!status && n != size) return kAudioHardwareBadPropertySizeError;
    return status;
}

// 进程对象编号与 PID 分属不同的编号空间。创建 tap 前再次双向核对。
static OSStatus checkOutput(MDOutput output) {
    AudioObjectPropertyAddress a = address(kAudioHardwarePropertyTranslatePIDToProcessObject, kAudioObjectPropertyScopeGlobal);
    pid_t pid = (pid_t)output.pid, actual = 0;
    AudioObjectID id = kAudioObjectUnknown;
    UInt32 size = sizeof(id), running = 0;
    if (pid <= 1 || !output.object) return kAudioHardwareBadObjectError;
    OSStatus status = AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, sizeof(pid), &pid, &size, &id);
    if (status) return status;
    if (!id) return kAudioHardwareNotRunningError;
    if (id != output.object || get(id, kAudioProcessPropertyPID, &actual, sizeof(actual)) || actual != pid) {
        return kAudioHardwareBadObjectError;
    }
    status = get(id, kAudioProcessPropertyIsRunningOutput, &running, sizeof(running));
    if (status) return status;
    return running ? noErr : kAudioHardwareNotRunningError;
}

int32_t MDPlayingProcesses(MDOutput **list, uint32_t *count) {
    AudioObjectPropertyAddress a = address(kAudioHardwarePropertyProcessObjectList, kAudioObjectPropertyScopeGlobal);
    // 读取长度后可能又有新音频进程接入。
    for (int attempt = 0; attempt < 3; attempt++) {
        UInt32 size = 0;
        OSStatus status = AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &a, 0, NULL, &size);
        if (status || !size) return status;
        AudioObjectID *objects = malloc(size);
        if (!objects) return kAudioHardwareUnspecifiedError;
        status = AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, objects);
        if (status) {
            free(objects);
            if (status == kAudioHardwareBadPropertySizeError) continue;
            return status;
        }
        UInt32 n = size / sizeof(AudioObjectID);
        MDOutput *outputs = calloc(n, sizeof(MDOutput));
        if (!outputs) {
            free(objects);
            return kAudioHardwareUnspecifiedError;
        }
        for (UInt32 i = 0; i < n; i++) {
            pid_t pid;
            UInt32 running;
            if (get(objects[i], kAudioProcessPropertyIsRunningOutput, &running, sizeof(running)) || !running) continue;
            if (get(objects[i], kAudioProcessPropertyPID, &pid, sizeof(pid))) continue;
            MDOutput output = {(uint32_t)pid, objects[i]};
            if (!checkOutput(output)) outputs[(*count)++] = output;
        }
        free(objects);
        *list = outputs;
        return noErr;
    }
    return kAudioHardwareBadPropertySizeError;
}

typedef struct {
    MDTapRing ring;
    UInt32 channels, sampleBytes;
} MDInput;

_Static_assert(__atomic_always_lock_free(sizeof(uint32_t), 0), "tap requires lock-free 32-bit atomics");
_Static_assert(__atomic_always_lock_free(sizeof(uint64_t), 0), "tap requires lock-free 64-bit atomics");

// 属性回调异步到达。通知只使当前缓冲失效，后续的核验和重建由采集 goroutine 完成。
static void invalidate(MDInput *input) {
    __atomic_store_n(&input->ring.invalid, 1, __ATOMIC_RELEASE);
}

// 单生产者。此处不进入 Go，不等待消费者，也不在实时线程整理平面数据。
static void receive(MDInput *input, const AudioBufferList *buffers, const AudioTimeStamp *time) {
    MDTapRing *r = &input->ring;
    __atomic_fetch_add(&r->callbacks, 1, __ATOMIC_RELAXED);
    if (__atomic_load_n(&r->invalid, __ATOMIC_ACQUIRE) || !buffers || !buffers->mNumberBuffers) return;
    uint32_t write = __atomic_load_n(&r->write, __ATOMIC_RELAXED);
    const uint32_t capacity = sizeof(r->slots)/sizeof(r->slots[0]);
    if (write - __atomic_load_n(&r->read, __ATOMIC_ACQUIRE) >= capacity) {
        __atomic_fetch_add(&r->lost, 1, __ATOMIC_RELAXED);
        return;
    }
    MDPacket *packet = &r->slots[write % capacity];
    UInt32 planes = buffers->mNumberBuffers;
    UInt32 channels = planes == 1 ? input->channels : 1;
    UInt32 bytes = buffers->mBuffers[0].mDataByteSize;
    if (!bytes) return;
    if ((planes != 1 && planes != input->channels) || bytes > sizeof(packet->data)/planes ||
        bytes % (input->sampleBytes * channels)) {
        invalidate(input);
        return;
    }
    for (UInt32 i = 0; i < planes; i++) {
        const AudioBuffer *b = &buffers->mBuffers[i];
        if (b->mNumberChannels != channels || b->mDataByteSize != bytes) {
            invalidate(input);
            return;
        }
        if (b->mData) memcpy(packet->data + i*bytes, b->mData, bytes);
        else memset(packet->data + i*bytes, 0, bytes);
    }
    packet->hostTime = time->mHostTime;
    packet->sampleTime = time->mFlags & kAudioTimeStampSampleTimeValid ? time->mSampleTime : -1;
    packet->frames = bytes/(input->sampleBytes * channels);
    packet->planes = planes;
    __atomic_store_n(&r->write, write + 1, __ATOMIC_RELEASE);
}

typedef struct {
    AudioObjectID object;
    AudioObjectPropertyAddress property;
} MDWatch;

// 由会话和已注册的 block 共同持有。即使注销后还有已派发的通知，也不会访问已释放的内存。
@interface MDTapBuffer : NSObject {
@public
    MDInput input;
}
@end

@implementation MDTapBuffer
@end

@interface MDTapSession : NSObject {
@public
    AudioObjectID tap, device;
    AudioDeviceIOProcID proc;
    BOOL started;
    MDTapBuffer *storage;
    AudioObjectPropertyListenerBlock listener;
    MDWatch *watches;
    unsigned watchCount;
}
@end

@implementation MDTapSession
- (void)dealloc { free(watches); }
@end

static dispatch_queue_t notifications(void) {
    return dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0);
}

static OSStatus watch(MDTapSession *s, AudioObjectID id, AudioObjectPropertySelector key, AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress a = address(key, scope);
    OSStatus status = AudioObjectAddPropertyListenerBlock(id, &a, notifications(), s->listener);
    if (!status) s->watches[s->watchCount++] = (MDWatch){id, a};
    return status;
}

static OSStatus monitor(MDTapSession *s, const MDOutput *outputs, uint32_t count, AudioObjectID stream) {
    MDTapBuffer *storage = s->storage;
    s->listener = ^(UInt32 n, const AudioObjectPropertyAddress *changes) {
        invalidate(&storage->input);
    };
    s->watches = calloc(6 + count, sizeof(MDWatch));
    if (!s->watches) return kAudioHardwareUnspecifiedError;
    const UInt32 global = kAudioObjectPropertyScopeGlobal;
    OSStatus status = watch(s, kAudioObjectSystemObject, kAudioHardwarePropertyDefaultOutputDevice, global);
    if (!status) status = watch(s, s->tap, kAudioTapPropertyFormat, global);
    if (!status) status = watch(s, stream, kAudioStreamPropertyVirtualFormat, global);
    if (!status) status = watch(s, s->device, kAudioDevicePropertyNominalSampleRate, global);
    if (!status) status = watch(s, s->device, kAudioDevicePropertyDeviceIsAlive, global);
    if (!status) status = watch(s, s->device, kAudioDevicePropertyStreams, kAudioObjectPropertyScopeInput);
    for (UInt32 i = 0; !status && i < count; i++) {
        status = watch(s, outputs[i].object, kAudioProcessPropertyDevices, kAudioObjectPropertyScopeOutput);
    }
    return status;
}

static OSStatus configure(MDTapSession *s, const MDOutput *outputs, UInt32 count, MDTap *result) {
    AudioObjectPropertyAddress a = address(kAudioDevicePropertyStreams, kAudioObjectPropertyScopeInput);
    AudioObjectID stream = kAudioObjectUnknown;
    UInt32 size = sizeof(stream);
    OSStatus status = AudioObjectGetPropertyData(s->device, &a, 0, NULL, &size, &stream);
    if (status) return status;
    if (!stream || size != sizeof(stream)) return kAudioHardwareBadPropertySizeError;
    MDTapBuffer *storage = s->storage = [MDTapBuffer new];
    if (!storage) return kAudioHardwareUnspecifiedError;
    MDInput *input = &storage->input;
    result->ring = &input->ring;
    result->step = "监听输出设备和采集格式";
    status = monitor(s, outputs, count, stream);
    if (status) return status;

    // tap 描述源格式。IOProc 读取的是聚合设备输入流的虚拟格式，位宽和采样率以该流为准。
    result->step = "读取采集格式";
    AudioStreamBasicDescription tapFormat, f;
    status = get(s->tap, kAudioTapPropertyFormat, &tapFormat, sizeof(tapFormat));
    if (!status) status = get(stream, kAudioStreamPropertyVirtualFormat, &f, sizeof(f));
    if (!status) status = get(s->device, kAudioDevicePropertyBufferFrameSize, &result->bufferFrames, sizeof(UInt32));
    if (status) return status;
    UInt32 flags = f.mFormatFlags;
    UInt32 channels = (flags & kAudioFormatFlagIsNonInterleaved) ? 1 : f.mChannelsPerFrame;
    if (tapFormat.mFormatID != kAudioFormatLinearPCM || tapFormat.mChannelsPerFrame != f.mChannelsPerFrame ||
        f.mFormatID != kAudioFormatLinearPCM || !(flags & (kAudioFormatFlagIsFloat | kAudioFormatFlagIsSignedInteger)) ||
        (flags & kAudioFormatFlagIsBigEndian) || !f.mChannelsPerFrame || f.mChannelsPerFrame > 32 ||
        !f.mBitsPerChannel || f.mBitsPerChannel > 64 || f.mBitsPerChannel % 8 ||
        f.mBytesPerFrame != channels * (f.mBitsPerChannel/8) ||
        !(f.mSampleRate > 0 && f.mSampleRate <= 768000) || f.mSampleRate != (UInt32)f.mSampleRate ||
        result->bufferFrames > sizeof(input->ring.slots[0].data)/(f.mChannelsPerFrame * (f.mBitsPerChannel/8))) {
        return kAudioDeviceUnsupportedFormatError;
    }
    result->rate = (uint32_t)f.mSampleRate;
    input->channels = result->channels = f.mChannelsPerFrame;
    result->bits = f.mBitsPerChannel;
    input->sampleBytes = f.mBitsPerChannel/8;
    result->floating = (flags & kAudioFormatFlagIsFloat) != 0;
    result->step = "AudioDeviceCreateIOProcIDWithBlock";
    // NULL 队列让系统直接调用 block。回调只取已分配的结构体地址。
    status = AudioDeviceCreateIOProcIDWithBlock(&s->proc, s->device, NULL,
        ^(const AudioTimeStamp *now, const AudioBufferList *buffers, const AudioTimeStamp *time,
          AudioBufferList *out, const AudioTimeStamp *outTime) {
            receive(&storage->input, buffers, time);
        });
    if (status) return status;
    result->step = "AudioDeviceStart";
    status = AudioDeviceStart(s->device, s->proc);
    s->started = !status;
    return status;
}

int32_t MDOpenTap(const MDOutput *outputs, uint32_t count, MDTap *result) {
    @autoreleasepool {
        result->step = "核验音频进程";
        if (@available(macOS 14.2, *)) {
            if (!count) return kAudioHardwareIllegalOperationError;
            NSMutableArray<NSNumber *> *ids = [NSMutableArray arrayWithCapacity:count];
            for (uint32_t i = 0; i < count; i++) {
                OSStatus status = checkOutput(outputs[i]);
                if (status) return status;
                [ids addObject:@(outputs[i].object)];
            }
            CATapDescription *description = [[CATapDescription alloc] initMonoMixdownOfProcesses:ids];
            description.name = @"MineDeck";
            description.exclusive = NO;
            description.privateTap = YES;
            description.muteBehavior = CATapUnmuted;
            if (@available(macOS 26.0, *)) [description setProcessRestoreEnabled:NO];
            if (!description || !description.processes.count) return kAudioHardwareIllegalOperationError;

            MDTapSession *s = [MDTapSession new];
            result->handle = (__bridge_retained void *)s;
            result->step = "AudioHardwareCreateProcessTap";
            OSStatus status = AudioHardwareCreateProcessTap(description, &s->tap);
            if (status) return status;
            // 只加入所选进程的 tap。聚合设备不包含物理输入或输出，也不更改默认设备。
            NSDictionary *config = @{
                @kAudioAggregateDeviceNameKey: @"MineDeck",
                @kAudioAggregateDeviceUIDKey: NSUUID.UUID.UUIDString,
                @kAudioAggregateDeviceIsPrivateKey: @YES,
                @kAudioAggregateDeviceTapAutoStartKey: @NO,
                @kAudioAggregateDeviceTapListKey: @[@{
                    @kAudioSubTapUIDKey: description.UUID.UUIDString,
                    @kAudioSubTapDriftCompensationKey: @YES
                }]
            };
            result->step = "AudioHardwareCreateAggregateDevice";
            status = AudioHardwareCreateAggregateDevice((__bridge CFDictionaryRef)config, &s->device);
            if (status) return status;
            result->step = "读取聚合设备输入流";
            return configure(s, outputs, count, result);
        }
        return kAudioHardwareUnsupportedOperationError;
    }
}

int32_t MDCloseTap(void *handle) {
    if (!handle) return noErr;
    @autoreleasepool {
        MDTapSession *s = (__bridge_transfer MDTapSession *)handle;
        OSStatus first = noErr;
        if (s->started) first = AudioDeviceStop(s->device, s->proc);
        OSStatus unregister = s->proc ? AudioDeviceDestroyIOProcID(s->device, s->proc) : noErr;
        if (!first) first = unregister;
        for (unsigned i = 0; i < s->watchCount; i++) {
            MDWatch w = s->watches[i];
            OSStatus status = AudioObjectRemovePropertyListenerBlock(w.object, &w.property, notifications(), s->listener);
            // 进程退出时，其音频对象可能已经一并消失。
            if (!first && status != kAudioHardwareBadObjectError) first = status;
        }
        if (s->device) {
            OSStatus status = AudioHardwareDestroyAggregateDevice(s->device);
            if (!first) first = status;
        }
        if (s->tap) {
            if (@available(macOS 14.2, *)) {
                OSStatus status = AudioHardwareDestroyProcessTap(s->tap);
                if (!first) first = status;
            }
        }
        return first;
    }
}
