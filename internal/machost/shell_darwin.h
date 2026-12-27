#pragma once
#include <stdlib.h>
int MDRun(const char *config);
void MDPost(const char *action, const char *value);
int MDHandlesScheme(const char *scheme);
void MDAlert(const char *message);
