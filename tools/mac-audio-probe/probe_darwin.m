//go:build darwin && cgo

#import "probe_darwin.h"
#import <AppKit/AppKit.h>
#import <CoreAudio/CoreAudio.h>

void MDProbeAlert(const char *title, const char *message, int start) {
    @autoreleasepool {
        if (start) {
            [NSApplication sharedApplication];
            [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
            [NSApp finishLaunching];
        }
        if (@available(macOS 14.0, *)) [NSApp activate];
        else [NSApp activateIgnoringOtherApps:YES];
        NSAlert *alert = [NSAlert new];
        alert.messageText = [NSString stringWithUTF8String:title];
        alert.informativeText = [NSString stringWithUTF8String:message];
        [alert addButtonWithTitle:@"好"];
        if (start) {
            // 开始提示自动关闭，用户只需处理系统授权。
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 2*NSEC_PER_SEC), dispatch_get_main_queue(), ^{
                if (NSApp.modalWindow == alert.window) [NSApp stopModal];
            });
        }
        [alert runModal];
        [alert.window orderOut:nil];
    }
}

void MDProbeEvents(void) {
    @autoreleasepool {
        NSEvent *event = [NSApp nextEventMatchingMask:NSEventMaskAny
            untilDate:[NSDate dateWithTimeIntervalSinceNow:0.05] inMode:NSDefaultRunLoopMode dequeue:YES];
        if (event) [NSApp sendEvent:event];
    }
}

static OSStatus objects(AudioObjectPropertySelector key, uint32_t **ids, uint32_t *count) {
    AudioObjectPropertyAddress a = {key, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    UInt32 size = 0;
    OSStatus status = AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &a, 0, NULL, &size);
    if (status || !size) return status;
    *ids = malloc(size);
    if (!*ids) return kAudioHardwareUnspecifiedError;
    status = AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, *ids);
    if (!status) *count = size/sizeof(AudioObjectID);
    return status;
}

// 只比较本进程可见的对象编号，不读取或保存其他应用的名称。
int32_t MDProbeInventory(int taps, uint32_t **ids, uint32_t *count) {
    if (@available(macOS 14.2, *)) {
        return objects(taps ? kAudioHardwarePropertyTapList : kAudioHardwarePropertyDevices, ids, count);
    }
    return kAudioHardwareUnsupportedOperationError;
}

// 音频进程对象可能在停止输出后保留。必须查看完整列表，不能按活动输出筛选。
int32_t MDProbeProcessPresent(uint32_t pid, uint32_t *present) {
    if (@available(macOS 14.2, *)) {
        AudioObjectID *ids = NULL;
        uint32_t count = 0;
        OSStatus status = objects(kAudioHardwarePropertyProcessObjectList, &ids, &count);
        AudioObjectPropertyAddress a = {kAudioProcessPropertyPID,
            kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
        *present = 0;
        for (uint32_t i = 0; i < count; i++) {
            pid_t actual = 0;
            UInt32 size = sizeof(actual);
            OSStatus err = AudioObjectGetPropertyData(ids[i], &a, 0, NULL, &size, &actual);
            if (err) {
                status = err;
            } else if (actual == (pid_t)pid) {
                *present = 1;
                status = noErr;
                break;
            }
        }
        free(ids);
        return status;
    }
    return kAudioHardwareUnsupportedOperationError;
}

int32_t MDProbeDefault(uint32_t *output) {
    AudioObjectPropertyAddress a = {kAudioHardwarePropertyDefaultOutputDevice,
        kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    UInt32 size = sizeof(*output);
    return AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, output);
}
