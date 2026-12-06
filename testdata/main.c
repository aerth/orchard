// example program: gcc -o bin/testc main.c liborchard.so
#include "liborchard.h"
#include <stdio.h>
#include <stdlib.h>

int streamer(char *o, char *th, int is_done) {
  printf("GOT");
  if (o != NULL) {
    printf("%s", o);
    fflush(stderr); // FLIPPED for example
  }
  if (th != NULL) {
    fprintf(stderr, "%s", o);
    fflush(stdout); // FLIPPED for example
  }
  if (is_done) {
    printf("\n");
    fflush(stdout);
  }
  return 0;
}

void oops() {
  // char *err = orcharderr();
  char *err = orchardtrace();
  if (err) {
    printf("Found error: %s\n", err);
    free(err);
  } else {
    printf("Unknown error.\n");
  }
}
int main(int argc, char **argv) {
  if (argc < 3) {
    printf("Usage: %s \"[system]\" \"[user]\"\n", argv[0]);
    return 1;
  }
  // 'oid' for this orchard run instance, setup and run.
  int oid = 0;
  int ret = 0;
  ret = orchard_setup_easy(oid, "read_file_v2"); // DEMO: for now, limit tool to one. 
  if (ret) {
	return 2;
  }
  ret = orchard_setup_stream(oid, 1, 2, 2, 2); // stdout , stderr
  if (ret) {
	return 3;
  }
  ret = orchard_setup_thinking(oid, "low", "\033[2mThinking\n", "\nDone Thinkin'\033[0m\n");
  if (ret) {
	return 4;
  }
  const char *sys = "you are a helpful assistant";
  const char *user = "";
  if (argc > 2) {
    sys = argv[1];
    user = argv[2];
  } else if (argc > 1) {
    user = argv[1];
  }
  printf("Running orchard_easy...\n");
  ret = orchard_easy(oid, sys, user, NULL);
  if (ret) {
    oops();
  } else {
    fflush(stdout);
  }

  return 0;
}
