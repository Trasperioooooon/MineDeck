#pragma once
#include <stdint.h>
#include <stdlib.h>

void MDProbeAlert(const char *title, const char *message, int start);
void MDProbeEvents(void);
uint64_t MDProbeNow(void);
int32_t MDProbeInventory(int taps, uint32_t **ids, uint32_t *count);
int32_t MDProbeProcessPresent(uint32_t pid, uint32_t *present);
int32_t MDProbeDefault(uint32_t *output);
int32_t MDStartTone(int frequency);
int32_t MDStopTone(void);
void MDRequestTone(int command);
uint64_t MDToneTime(void);
