#pragma once
#include <stdint.h>
#include <stdlib.h>

typedef struct {
    uint32_t pid, object;
} MDOutput;

typedef struct {
    uint64_t hostTime;
    double sampleTime;
    uint32_t frames, planes;
    uint8_t data[65536];
} MDPacket;

typedef struct {
    uint32_t write, read, lost, invalid;
    uint64_t callbacks;
    MDPacket slots[32];
} MDTapRing;

typedef struct {
    void *handle;
    MDTapRing *ring;
    const char *step;
    uint32_t rate, channels, bits, floating, bufferFrames;
} MDTap;

int MDTapVersion(uint32_t *version);
char *MDProgramName(int pid);
int32_t MDPlayingProcesses(MDOutput **list, uint32_t *count);
int32_t MDOpenTap(const MDOutput *outputs, uint32_t count, MDTap *result);
int32_t MDCloseTap(void *handle);
