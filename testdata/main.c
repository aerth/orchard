// example program: gcc -o bin/testc main.c liborchard.so
#include "liborchard.h"
#include <stdio.h>
#include <stdlib.h>

int streamer(char *o, char *th, int is_done) {
  printf("GOT");
  if (o != NULL) {
    printf("%s", o);
    fflush(stdout);
    free(o);
  }
  if (th != NULL) {
    fprintf(stderr, "%s", o);
    fflush(stderr);
    free(o);
  }
  if (is_done) {
    printf("\n");
    fflush(stdout);
  }
  return 0;
}

void oops() {
  printf("Orchard run failed. Fetching error details...\n");
  // char *err = orcharderr();
  char *err = orchardtrace();
  if (err) {
    printf("Error: %s\n", err);
    free(err);
  }
}
int main(int argc, char **argv) {
  if (argc < 3) {
    printf("Usage: %s \"[system]\" \"[user]\"\n", argv[0]);
    return 1;
  }
  // 'oid' for this orchard run instance, setup and run.
  int oid = 0;
  orchard_setup_stream(oid, 1, 2, 2, 2); // stdout , stderr
  orchard_setup_easy(oid, "read_file_v2");
  orchard_setup_thinking(oid, "low", "\033[2mThinking\n", "\nDone Thinkin'\033[0m\n");
  const char *sys = "you are a helpful assistant";
  const char *user = "";
  if (argc > 2) {
    sys = argv[1];
    user = argv[2];
  } else if (argc > 1) {
    user = argv[1];
  }
  printf("Running orchard_easy...\n");
  int res = orchard_easy(oid, sys, user, NULL);
  if (res) {
    oops();
  } else {
    fflush(stdout);
  }

  return 0;
}
