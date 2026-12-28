#pragma once
#include <stdlib.h>
int MDRun(const char *config);
int MDShowSplash(const char *config, const void *png, size_t length);
void MDPumpSplash(void);
void MDCloseSplash(void);
void MDPost(const char *action, const char *value);
int MDHandlesScheme(const char *scheme);
void MDAlert(const char *message);
