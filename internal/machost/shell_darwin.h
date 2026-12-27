#pragma once
#include <stdlib.h>
int MDRun(const char *config);
void MDPost(const char *action, const char *value);
void MDAlert(const char *message);
