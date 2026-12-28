//go:build darwin && cgo

#import "probe_darwin.h"
#import <AudioUnit/AudioUnit.h>
#import <math.h>
#import <stdatomic.h>
#import <time.h>

// 每个发声进程只打开一路默认输出。采集和播放都使用系统启动以来的单调时间。
static AudioUnit unit;
static _Atomic int request;
static _Atomic uint64_t onset;
static float wave[48000];
static UInt32 indexInWave;
static int remaining;

uint64_t MDProbeNow(void) { return clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }
uint64_t MDToneTime(void) { return atomic_load(&onset); }

void MDRequestTone(int command) {
    atomic_store(&onset, 0);
    atomic_store(&request, command);
}

static OSStatus render(void *ref, AudioUnitRenderActionFlags *flags, const AudioTimeStamp *time,
                       UInt32 bus, UInt32 frames, AudioBufferList *buffers) {
    if (!frames || buffers->mNumberBuffers != 1 || !buffers->mBuffers[0].mData ||
        buffers->mBuffers[0].mDataByteSize < frames*2*sizeof(float)) return kAudio_ParamError;
    int command = atomic_exchange(&request, 0);
    if (command) {
        indexInWave = 0;
        remaining = command == 'p' ? 9600 : command == 's' ? 0 : -1;
        atomic_store(&onset, MDProbeNow());
    }
    float *samples = buffers->mBuffers[0].mData;
    for (UInt32 i = 0; i < frames; i++) {
        float sample = remaining ? wave[indexInWave++ % 48000] : 0;
        if (remaining > 0) remaining--;
        *samples++ = sample;
        *samples++ = sample;
    }
    return noErr;
}

int32_t MDStopTone(void) {
    if (!unit) return noErr;
    OSStatus stop = AudioOutputUnitStop(unit);
    OSStatus uninitialize = AudioUnitUninitialize(unit);
    OSStatus dispose = AudioComponentInstanceDispose(unit);
    unit = NULL;
    return stop ? stop : uninitialize ? uninitialize : dispose;
}

int32_t MDStartTone(int frequency) {
    // 单音峰值约 −36.48 dBFS，两个同相叠加的上限也低于 −30 dBFS。
    for (int i = 0; i < 48000; i++) wave[i] = 0.015f * sin(2*M_PI*frequency*i/48000);
    AudioComponentDescription desc = {kAudioUnitType_Output, kAudioUnitSubType_DefaultOutput,
        kAudioUnitManufacturer_Apple, 0, 0};
    AudioComponent component = AudioComponentFindNext(NULL, &desc);
    if (!component) return kAudio_ParamError;
    OSStatus status = AudioComponentInstanceNew(component, &unit);
    if (status) return status;
    AudioStreamBasicDescription format = {
        48000, kAudioFormatLinearPCM, kAudioFormatFlagsNativeFloatPacked, 8, 1, 8, 2, 32, 0
    };
    status = AudioUnitSetProperty(unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input,
                                  0, &format, sizeof(format));
    AURenderCallbackStruct callback = {render, NULL};
    if (!status) status = AudioUnitSetProperty(unit, kAudioUnitProperty_SetRenderCallback,
                                               kAudioUnitScope_Input, 0, &callback, sizeof(callback));
    if (!status) status = AudioUnitInitialize(unit);
    MDRequestTone('a');
    if (!status) status = AudioOutputUnitStart(unit);
    if (status) MDStopTone();
    return status;
}
