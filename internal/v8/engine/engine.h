#ifndef AZALEAJS_V8_ENGINE_H
#define AZALEAJS_V8_ENGINE_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// What passes between Go and JavaScript. Texts are UTF-8 with their length. Those in an out of az_eval and az_call are freed with
// az_free_text.
enum {
	AZ_UNDEFINED,
	AZ_NULL,
	AZ_BOOL,
	AZ_INT,
	AZ_NUMBER,
	AZ_TEXT,
	AZ_JSON, // an object as JSON text
	AZ_ERROR,
};

typedef struct az_value {
	int kind;
	double number;
	char *text;
	size_t length;
} az_value;

typedef struct az_vm az_vm;

// The host's functions, called on the thread that is in the vm. `host` is what az_new was given. What they answer in out
// has to live until the vm calls the host again; the vm copies it.
typedef struct az_host {
	void (*native)(uintptr_t host, int index, const az_value *arguments, int count, az_value *out);
	void (*resolve)(uintptr_t host, const az_value *base, const az_value *name, az_value *out);
	void (*load)(uintptr_t host, const az_value *name, az_value *out);
	void (*job_error)(uintptr_t host, const az_value *text);
} az_host;

const char *az_version(void);
// Once per process, before anything else.
void az_start(const az_host *host, int threads, const char *flags);
az_vm *az_new(uintptr_t host, size_t heap_max);
void az_free(az_vm *vm);
void az_free_text(char *text);
// A function of the host as globalThis[name]: calls azaleajsNative with its index.
bool az_native(az_vm *vm, const char *name, size_t name_length, int index);
// Runs a script, or a module until its promise settles. out is AZ_ERROR with the description of what it threw.
void az_eval(az_vm *vm, const char *source, size_t length, bool is_module, az_value *out);
// Calls globalThis[name](args...); the texts of args stay the caller's.
void az_call(az_vm *vm, const char *name, size_t name_length, const az_value *args, int count, az_value *out);
// Runs the promise jobs until there are none, and V8's own tasks.
void az_run_jobs(az_vm *vm);

#endif
