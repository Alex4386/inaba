// A program that carries the host: starts it, offers a desktop, sends frames from another
// thread, and stops it, twice. Run by `make libinaba-test`.
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "libinaba.h"

static int states, logs, calls;

static void on_log(void *ctx, const uint8_t *data, size_t len) { logs++; }
static void on_state(void *ctx, const uint8_t *data, size_t len) { states++; }

// Answers every desktop call with nothing, from the calling thread.
static void on_desktop(void *ctx, uint64_t call, int32_t op, const uint8_t *req, size_t len) {
  calls++;
  inaba_desktop_reply(call, NULL, 0, NULL);
}

static void *frames(void *arg) {
  static uint8_t pixels[64 * 64 * 4];
  for (int i = 0; i < 1000; i++) inaba_desktop_frame(1, pixels, sizeof pixels, 64, 64, 64 * 4, (uint64_t)i);
  return NULL;
}

// The state field of an EmbedStatus: field 1, a varint, absent when zero.
static int state_of(const uint8_t *b, size_t n) { return n >= 2 && b[0] == 0x08 ? b[1] : 0; }

static int status(void) {
  uint8_t *out;
  size_t n;
  if (inaba_status(&out, &n) != 0) return -1;
  int s = state_of(out, n);
  inaba_free(out);
  return s;
}

int main(void) {
  char dir[] = "/tmp/libinaba-smoke-XXXXXX";
  if (!mkdtemp(dir)) return perror("mkdtemp"), 1;
  // EmbedConfig{data_dir = 3, listen = 6}, by hand: a tag, a length, the bytes.
  const char *listen = "127.0.0.1:18497";
  uint8_t config[256];
  size_t n = 0;
  config[n++] = 0x1a, config[n++] = (uint8_t)strlen(dir);
  memcpy(config + n, dir, strlen(dir)), n += strlen(dir);
  config[n++] = 0x32, config[n++] = (uint8_t)strlen(listen);
  memcpy(config + n, listen, strlen(listen)), n += strlen(listen);

  inaba_set_log(on_log, NULL);
  inaba_set_state(on_state, NULL);
  inaba_register_desktop(on_desktop, NULL);

  uint8_t *out;
  size_t out_len;
  if (inaba_start((const uint8_t *)"\xff\xff", 2, &out, &out_len) == 0 || out_len == 0) return fprintf(stderr, "bytes that are no config started\n"), 1;
  inaba_free(out);

  for (int round = 0; round < 2; round++) {
    if (inaba_start(config, n, &out, &out_len) != 0) return fprintf(stderr, "start failed: %.*s\n", (int)out_len, out), 1;
    inaba_free(out);
    for (int i = 0; i < 100 && status() != 2; i++) usleep(50 * 1000);
    if (status() != 2) return fprintf(stderr, "round %d: state %d, not running\n", round, status()), 1;
    pthread_t t[4];
    for (int i = 0; i < 4; i++) pthread_create(&t[i], NULL, frames, NULL);
    for (int i = 0; i < 4; i++) pthread_join(t[i], NULL);
    inaba_stop();
    if (status() != 0) return fprintf(stderr, "round %d: state %d after stop\n", round, status()), 1;
  }
  inaba_register_desktop(NULL, NULL);
  char cmd[300];
  snprintf(cmd, sizeof cmd, "rm -rf '%s'", dir);
  system(cmd);
  if (states < 4 || logs == 0) return fprintf(stderr, "callbacks: %d states, %d log lines\n", states, logs), 1;
  printf("ok: %d state changes, %d log lines, %d desktop calls\n", states, logs, calls);
  return 0;
}
