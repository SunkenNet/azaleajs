// V8 behind a few functions, on the C interface that rusty_v8 (Deno's V8 library) exports beside V8 itself: every handle
// is a pointer, and a reference to one is the same pointer. Its header is src/binding.cc in that repository; scripts/v8.sh
// pins the version.
#include "engine.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef const void *handle;

enum { BINDING_FALSE, BINDING_TRUE, BINDING_NOTHING };
enum { NEW_STRING, INTERNALIZED_STRING };
enum { MODULE_UNINSTANTIATED, MODULE_INSTANTIATING, MODULE_INSTANTIATED };
enum { PROMISE_PENDING, PROMISE_FULFILLED, PROMISE_REJECTED };
enum { REPLACE_INVALID_UTF8 = 2 };

typedef struct create_params {
	void *code_event_handler;
	struct {
		size_t code_range, old_max, young_max, old_first, young_first;
		uint64_t physical_memory;
		uint32_t *stack_limit;
	} constraints;
	void *snapshot_blob, *counter_lookup, *create_histogram, *add_histogram;
	void *allocator;
	void *allocator_shared[2];
	void *external_references;
	bool allow_atomics_wait;
	void *fatal_error, *oom_error, *cpp_heap;
} create_params;

typedef struct callback_parts {
	void *isolate;
	void *result;
	handle data;
	int count;
} callback_parts;

// These two answer with a MaybeLocal. It is one pointer, but a class: Windows returns it at an address that comes before
// the arguments.
#ifdef _WIN32
typedef handle *(*resolve_module)(handle *out, handle context, handle specifier, handle attributes, handle referrer);
typedef handle *(*import_module)(handle *out, handle context, handle options, handle base, handle specifier, handle attributes);
#else
typedef handle (*resolve_module)(handle context, handle specifier, handle attributes, handle referrer);
typedef handle (*import_module)(handle context, handle options, handle base, handle specifier, handle attributes);
#endif

extern const char *v8__V8__GetVersion(void);
extern void v8__V8__SetFlagsFromString(const char *flags, size_t length);
extern void *v8__Platform__NewDefaultPlatform(int threads, bool idle_tasks);
extern bool v8__Platform__PumpMessageLoop(void *platform, void *isolate, bool wait);
extern void v8__Platform__NotifyIsolateShutdown(void *platform, void *isolate);
extern void v8__V8__InitializePlatform(void *platform);
extern void v8__V8__Initialize(void);
extern size_t v8__Isolate__CreateParams__SIZEOF(void);
extern void v8__Isolate__CreateParams__CONSTRUCT(create_params *params);
extern void v8__ResourceConstraints__ConfigureDefaultsFromHeapSize(void *constraints, size_t first, size_t max);
extern void *v8__ArrayBuffer__Allocator__NewDefaultAllocator(void);
extern void v8__ArrayBuffer__Allocator__DELETE(void *allocator);
extern void *v8__Isolate__New(const create_params *params);
extern void v8__Isolate__Dispose(void *isolate);
extern void v8__Isolate__Enter(void *isolate);
extern void v8__Isolate__Exit(void *isolate);
extern void *v8__Isolate__GetCurrent(void);
extern void *v8__Isolate__GetData(void *isolate, uint32_t slot);
extern void v8__Isolate__SetData(void *isolate, uint32_t slot, void *data);
extern void v8__Isolate__SetMicrotasksPolicy(void *isolate, int policy);
extern void v8__Isolate__PerformMicrotaskCheckpoint(void *isolate);
extern void v8__Isolate__SetHostImportModuleDynamicallyCallback(void *isolate, import_module callback);
extern bool v8__Isolate__AddMessageListener(void *isolate, void (*listener)(handle message, handle error));
extern handle v8__Isolate__ThrowException(void *isolate, handle exception);
extern void v8__HandleScope__CONSTRUCT(void *scope, void *isolate);
extern void v8__HandleScope__DESTRUCT(void *scope);
extern void v8__TryCatch__CONSTRUCT(void *scope, void *isolate);
extern void v8__TryCatch__DESTRUCT(void *scope);
extern bool v8__TryCatch__HasCaught(const void *scope);
extern handle v8__TryCatch__Exception(const void *scope);
extern handle v8__TryCatch__Message(const void *scope);
extern handle v8__TryCatch__ReThrow(void *scope);
extern void v8__TryCatch__Reset(void *scope);
extern handle v8__Local__New(void *isolate, handle other);
extern handle v8__Global__New(void *isolate, handle other);
extern void v8__Global__Reset(handle global);
extern handle v8__Context__New(void *isolate, handle global_template, handle global_object, void *queue);
extern void v8__Context__Enter(handle context);
extern void v8__Context__Exit(handle context);
extern handle v8__Context__Global(handle context);
extern handle v8__String__NewFromUtf8(void *isolate, const char *text, int kind, int length);
extern int v8__String__Utf8Length(handle text, void *isolate);
extern size_t v8__String__WriteUtf8_v2(handle text, void *isolate, char *buffer, size_t capacity, int flags, size_t *read);
extern bool v8__Value__IsUndefined(handle value);
extern bool v8__Value__IsNull(handle value);
extern bool v8__Value__IsBoolean(handle value);
extern bool v8__Value__IsNumber(handle value);
extern bool v8__Value__IsInt32(handle value);
extern bool v8__Value__IsString(handle value);
extern bool v8__Value__IsFunction(handle value);
extern bool v8__Value__IsObject(handle value);
extern bool v8__Value__BooleanValue(handle value, void *isolate);
extern handle v8__Value__ToString(handle value, handle context);
extern double v8__Number__Value(handle number);
extern handle v8__Number__New(void *isolate, double value);
extern handle v8__Integer__New(void *isolate, int32_t value);
extern handle v8__Boolean__New(void *isolate, bool value);
extern handle v8__Null(void *isolate);
extern handle v8__Undefined(void *isolate);
extern handle v8__JSON__Parse(handle context, handle text);
extern handle v8__JSON__Stringify(handle context, handle value);
extern handle v8__Object__Get(handle object, handle context, handle key);
extern int v8__Object__Set(handle object, handle context, handle key, handle value);
extern handle v8__Function__New(handle context, void (*callback)(const void *info), handle data, int length,
                                int constructs, int side_effects);
extern handle v8__Function__Call(handle function, handle context, handle self, int count, const handle *arguments);
extern callback_parts v8__FunctionCallbackInfo__GetParts(const void *info);
extern handle v8__FunctionCallbackInfo__Get(const void *info, int index);
extern void v8__ReturnValue__Value__Set(void *result, handle value);
extern handle v8__Exception__ReferenceError(handle message);
extern int v8__Message__GetLineNumber(handle message, handle context);
extern int v8__Message__GetStartColumn(handle message);
extern void v8__ScriptOrigin__CONSTRUCT(void *origin, handle name, int line, int column, bool shared, int id,
                                        handle source_map, bool opaque, bool is_wasm, bool is_module, handle options);
extern handle v8__Script__Compile(handle context, handle source, const void *origin);
extern handle v8__Script__Run(handle script, handle context);
extern void v8__ScriptCompiler__Source__CONSTRUCT(void *source, handle text, const void *origin, void *cache);
extern void v8__ScriptCompiler__Source__DESTRUCT(void *source);
extern handle v8__ScriptCompiler__CompileModule(void *isolate, void *source, int options, int no_cache_reason);
extern int v8__Module__GetStatus(handle module);
extern int v8__Module__GetIdentityHash(handle module);
extern int v8__Module__InstantiateModule(handle module, handle context, resolve_module resolve, void *resolve_source);
extern handle v8__Module__Evaluate(handle module, handle context);
extern handle v8__Module__GetModuleNamespace(handle module);
extern handle v8__Promise__Resolver__New(handle context);
extern handle v8__Promise__Resolver__GetPromise(handle resolver);
extern int v8__Promise__Resolver__Reject(handle resolver, handle context, handle reason);
extern int v8__Promise__State(handle promise);
extern handle v8__Promise__Result(handle promise);

typedef struct loaded {
	char *name;
	size_t length;
	int hash;
	handle module; // a global
	struct loaded *next;
} loaded;

struct az_vm {
	void *isolate;
	void *allocator;
	uintptr_t host;
	handle context;  // globals
	handle describe; // what helpers returns
	handle type_name;
	handle finish;
	loaded *modules;
};

static void *platform;
static az_host host;

void az_start(const az_host *its, int threads, const char *flags) {
	host = *its;
	v8__V8__SetFlagsFromString(flags, strlen(flags));
	platform = v8__Platform__NewDefaultPlatform(threads, false);
	v8__V8__InitializePlatform(platform);
	v8__V8__Initialize();
}

void az_free_text(char *text) { free(text); }

const char *az_version(void) { return v8__V8__GetVersion(); }

// ---------------------------------------------------------------------------------------------------------------
// Scopes. V8 builds them in place; the sizes are its own (3 or 4 words, and 6), rounded up.

typedef struct scope {
	uintptr_t handles[8];
	handle context;
} scope;

static void enter(az_vm *vm, scope *s) {
	v8__Isolate__Enter(vm->isolate);
	v8__HandleScope__CONSTRUCT(s->handles, vm->isolate);
	s->context = v8__Local__New(vm->isolate, vm->context);
	v8__Context__Enter(s->context);
}

static void leave(az_vm *vm, scope *s) {
	v8__Context__Exit(s->context);
	v8__HandleScope__DESTRUCT(s->handles);
	v8__Isolate__Exit(vm->isolate);
}

typedef struct attempt {
	uintptr_t words[12];
} attempt;

// ---------------------------------------------------------------------------------------------------------------
// Values

static handle text_of(void *isolate, const char *text, size_t length) {
	return length > INT32_MAX ? NULL : v8__String__NewFromUtf8(isolate, text, NEW_STRING, (int)length);
}

static handle name_of(void *isolate, const char *text) {
	return v8__String__NewFromUtf8(isolate, text, INTERNALIZED_STRING, -1);
}

static char *copy_text(void *isolate, handle text, size_t *length) {
	int size = v8__String__Utf8Length(text, isolate);
	char *out = malloc((size_t)size + 1);
	*length = v8__String__WriteUtf8_v2(text, isolate, out, (size_t)size, REPLACE_INVALID_UTF8, NULL);
	out[*length] = 0;
	return out;
}

static handle to_script(az_vm *vm, handle context, const az_value *value) {
	void *isolate = vm->isolate;
	handle text;
	switch (value->kind) {
	case AZ_NULL:
		return v8__Null(isolate);
	case AZ_BOOL:
		return v8__Boolean__New(isolate, value->number != 0);
	case AZ_INT:
		return v8__Integer__New(isolate, (int32_t)value->number);
	case AZ_NUMBER:
		return v8__Number__New(isolate, value->number);
	case AZ_TEXT:
		text = text_of(isolate, value->text, value->length);
		return text ? text : v8__Undefined(isolate);
	case AZ_JSON:
		text = text_of(isolate, value->text, value->length);
		return text ? v8__JSON__Parse(context, text) : NULL;
	}
	return v8__Undefined(isolate);
}

static void to_host(az_vm *vm, handle context, handle value, az_value *out) {
	void *isolate = vm->isolate;
	*out = (az_value){.kind = AZ_UNDEFINED};
	if (v8__Value__IsString(value)) {
		out->kind = AZ_TEXT;
		out->text = copy_text(isolate, value, &out->length);
	} else if (v8__Value__IsNumber(value)) {
		out->kind = v8__Value__IsInt32(value) ? AZ_INT : AZ_NUMBER;
		out->number = v8__Number__Value(value);
	} else if (v8__Value__IsBoolean(value)) {
		out->kind = AZ_BOOL;
		out->number = v8__Value__BooleanValue(value, isolate);
	} else if (v8__Value__IsNull(value)) {
		out->kind = AZ_NULL;
	} else if (v8__Value__IsObject(value) && !v8__Value__IsFunction(value)) {
		handle text = v8__JSON__Stringify(context, value);
		if (text) {
			out->kind = AZ_JSON;
			out->text = copy_text(isolate, text, &out->length);
		}
	}
}

// ---------------------------------------------------------------------------------------------------------------
// Errors

static void set_text(az_value *out, int kind, const char *text) {
	out->kind = kind;
	out->length = strlen(text);
	out->text = malloc(out->length + 1);
	memcpy(out->text, text, out->length + 1);
}

// The description of a thrown value, by the helper that knows how scripts print theirs.
static void describe(az_vm *vm, handle context, handle thrown, az_value *out) {
	void *isolate = vm->isolate;
	attempt inner;
	v8__TryCatch__CONSTRUCT(&inner, isolate);
	handle text = NULL;
	if (thrown && vm->describe)
		text = v8__Function__Call(v8__Local__New(isolate, vm->describe), context, v8__Undefined(isolate), 1, &thrown);
	if (!text && thrown) text = v8__Value__ToString(thrown, context);
	if (text && v8__Value__IsString(text)) {
		out->kind = AZ_ERROR;
		out->text = copy_text(isolate, text, &out->length);
	} else {
		set_text(out, AZ_ERROR, "the script was stopped");
	}
	v8__TryCatch__DESTRUCT(&inner);
}

static void set_stack(void *isolate, handle context, handle error, const char *stack) {
	if (v8__Value__IsObject(error))
		v8__Object__Set(error, context, name_of(isolate, "stack"), text_of(isolate, stack, strlen(stack)));
}

static void throw_loader_error(az_vm *vm, handle context, const az_value *why) {
	handle message = text_of(vm->isolate, why->text ? why->text : "", why->length);
	handle error = v8__Exception__ReferenceError(message);
	set_stack(vm->isolate, context, error, "");
	v8__Isolate__ThrowException(vm->isolate, error);
}

static void job_failed(handle message, handle error) {
	(void)message;
	void *isolate = v8__Isolate__GetCurrent();
	az_vm *vm = v8__Isolate__GetData(isolate, 0);
	uintptr_t handles[8];
	v8__HandleScope__CONSTRUCT(handles, isolate);
	az_value text = {0};
	describe(vm, v8__Local__New(isolate, vm->context), error, &text);
	host.job_error(vm->host, &text);
	free(text.text);
	v8__HandleScope__DESTRUCT(handles);
}

// ---------------------------------------------------------------------------------------------------------------
// Modules

static loaded *module_named(az_vm *vm, const char *name, size_t length) {
	for (loaded *m = vm->modules; m; m = m->next)
		if (m->length == length && memcmp(m->name, name, length) == 0) return m;
	return NULL;
}

static const loaded *module_behind(az_vm *vm, handle module) {
	int hash = v8__Module__GetIdentityHash(module);
	for (loaded *m = vm->modules; m; m = m->next)
		if (m->hash == hash) return m;
	return NULL;
}

static handle compile_module(az_vm *vm, handle context, const char *name, size_t name_length, const char *source, size_t length) {
	void *isolate = vm->isolate;
	uintptr_t origin[16], input[40];
	handle text = text_of(isolate, source, length), resource = text_of(isolate, name, name_length);
	if (!text || !resource) return NULL;
	attempt inner;
	v8__TryCatch__CONSTRUCT(&inner, isolate);
	v8__ScriptOrigin__CONSTRUCT(origin, resource, 0, 0, false, -1, NULL, false, false, true, NULL);
	v8__ScriptCompiler__Source__CONSTRUCT(input, text, origin, NULL);
	handle module = v8__ScriptCompiler__CompileModule(isolate, input, 0, 0);
	v8__ScriptCompiler__Source__DESTRUCT(input);
	if (!module && v8__TryCatch__HasCaught(&inner)) {
		// a syntax error's own stack says nothing of where it is
		handle message = v8__TryCatch__Message(&inner);
		size_t size = name_length + 64;
		char *stack = malloc(size);
		snprintf(stack, size, "    at %.*s:%d:%d\n", (int)name_length, name, message ? v8__Message__GetLineNumber(message, context) : 0,
		         message ? v8__Message__GetStartColumn(message) + 1 : 0);
		set_stack(isolate, context, v8__TryCatch__Exception(&inner), stack);
		free(stack);
		v8__TryCatch__ReThrow(&inner);
	}
	v8__TryCatch__DESTRUCT(&inner);
	return module;
}

// The module `name` stands for in `base`, compiled once. NULL with an exception when there is none.
static handle load_module(az_vm *vm, handle context, const char *base, size_t base_length, char *name, size_t name_length) {
	const az_value from = {.kind = AZ_TEXT, .text = (char *)base, .length = base_length};
	const az_value wanted = {.kind = AZ_TEXT, .text = name, .length = name_length};
	az_value found = {0}, source = {0};
	host.resolve(vm->host, &from, &wanted, &found);
	if (found.kind == AZ_ERROR) {
		throw_loader_error(vm, context, &found);
		return NULL;
	}
	loaded *known = module_named(vm, found.text, found.length);
	if (known) return v8__Local__New(vm->isolate, known->module);
	az_value resolved = {.kind = AZ_TEXT, .text = malloc(found.length + 1), .length = found.length};
	memcpy(resolved.text, found.text, found.length);
	handle module = NULL;
	host.load(vm->host, &resolved, &source);
	if (source.kind == AZ_ERROR) {
		throw_loader_error(vm, context, &source);
	} else {
		module = compile_module(vm, context, resolved.text, resolved.length, source.text, source.length);
	}
	if (!module) {
		free(resolved.text);
		return NULL;
	}
	loaded *m = malloc(sizeof *m);
	*m = (loaded){.name = resolved.text, .length = resolved.length, .hash = v8__Module__GetIdentityHash(module),
	              .module = v8__Global__New(vm->isolate, module), .next = vm->modules};
	vm->modules = m;
	return module;
}

static handle on_resolve(handle context, handle specifier, handle attributes, handle referrer) {
	(void)attributes;
	void *isolate = v8__Isolate__GetCurrent();
	az_vm *vm = v8__Isolate__GetData(isolate, 0);
	const loaded *base = module_behind(vm, referrer);
	size_t length;
	char *name = copy_text(isolate, specifier, &length);
	handle module = load_module(vm, context, base ? base->name : "<eval>", base ? base->length : 6, name, length);
	free(name);
	return module;
}

#ifdef _WIN32
static handle *resolve_callback(handle *out, handle context, handle specifier, handle attributes, handle referrer) {
	*out = on_resolve(context, specifier, attributes, referrer);
	return out;
}
#else
static const resolve_module resolve_callback = on_resolve;
#endif

static bool instantiate(handle module, handle context) {
	return v8__Module__GetStatus(module) >= MODULE_INSTANTIATED ||
	       v8__Module__InstantiateModule(module, context, resolve_callback, NULL) == BINDING_TRUE;
}

static handle on_import(handle context, handle options, handle base, handle specifier, handle attributes) {
	(void)options, (void)attributes;
	void *isolate = v8__Isolate__GetCurrent();
	az_vm *vm = v8__Isolate__GetData(isolate, 0);
	size_t base_length = 0, name_length;
	char *from = v8__Value__IsString(base) ? copy_text(isolate, base, &base_length) : NULL;
	char *name = copy_text(isolate, specifier, &name_length);
	attempt inner;
	v8__TryCatch__CONSTRUCT(&inner, isolate);
	handle promise = NULL;
	handle module = load_module(vm, context, from ? from : "<input>", from ? base_length : 7, name, name_length);
	if (module && instantiate(module, context)) {
		handle done = v8__Module__Evaluate(module, context);
		if (done) {
			handle arguments[] = {done, v8__Module__GetModuleNamespace(module)};
			promise = v8__Function__Call(v8__Local__New(isolate, vm->finish), context, v8__Undefined(isolate), 2, arguments);
		}
	}
	if (!promise && v8__TryCatch__HasCaught(&inner)) {
		handle reason = v8__TryCatch__Exception(&inner);
		v8__TryCatch__Reset(&inner);
		handle resolver = v8__Promise__Resolver__New(context);
		if (resolver) {
			v8__Promise__Resolver__Reject(resolver, context, reason);
			promise = v8__Promise__Resolver__GetPromise(resolver);
		}
	}
	v8__TryCatch__DESTRUCT(&inner);
	free(from);
	free(name);
	return promise;
}

#ifdef _WIN32
static handle *import_callback(handle *out, handle context, handle options, handle base, handle specifier, handle attributes) {
	*out = on_import(context, options, base, specifier, attributes);
	return out;
}
#else
static const import_module import_callback = on_import;
#endif

// ---------------------------------------------------------------------------------------------------------------
// The host's functions

enum { ARGUMENTS_MAX = 12 };

static void on_native(const void *info) {
	callback_parts parts = v8__FunctionCallbackInfo__GetParts(info);
	az_vm *vm = v8__Isolate__GetData(parts.isolate, 0);
	handle context = v8__Local__New(parts.isolate, vm->context);
	az_value arguments[ARGUMENTS_MAX], out = {0};
	int count = parts.count < ARGUMENTS_MAX ? parts.count : ARGUMENTS_MAX;
	for (int i = 0; i < count; i++) to_host(vm, context, v8__FunctionCallbackInfo__Get(info, i), &arguments[i]);
	host.native(vm->host, (int)v8__Number__Value(parts.data), arguments, count, &out);
	for (int i = 0; i < count; i++)
		if (arguments[i].kind == AZ_TEXT || arguments[i].kind == AZ_JSON) free(arguments[i].text);
	handle value = to_script(vm, context, &out);
	if (value) v8__ReturnValue__Value__Set(&parts.result, value);
}

bool az_native(az_vm *vm, const char *name, size_t name_length, int index) {
	scope s;
	enter(vm, &s);
	handle data = v8__Integer__New(vm->isolate, index);
	handle function = v8__Function__New(s.context, on_native, data, 0, 0, 0);
	bool ok = function && v8__Object__Set(v8__Context__Global(s.context), s.context, text_of(vm->isolate, name, name_length), function) == BINDING_TRUE;
	leave(vm, &s);
	return ok;
}

// ---------------------------------------------------------------------------------------------------------------
// Running

// Error.stack as the scripts know it from QuickJS: the frames alone, `    at <function> (<file>:<line>:<column>)`, without the message before
// them. `localeCompare` orders by code points as it did there, and answers -1, 0 or 1.
static const char helpers[] =
	"(() => {\n"
	"  Error.stackTraceLimit = 32;\n"
	"  Error.prepareStackTrace = (error, frames) => {\n"
	"    let out = '';\n"
	"    for (const frame of frames) {\n"
	"      const called = frame.getFunctionName();\n"
	"      const name = !called || (called === 'eval' && frame.isEval()) ? '<anonymous>' : called;\n"
	"      const place = frame.isNative() ? 'native' : (frame.getScriptNameOrSourceURL() || '<input>') + ':' + frame.getLineNumber() + ':' + frame.getColumnNumber();\n"
	"      out += '    at ' + name + ' (' + place + ')\\n';\n"
	"    }\n"
	"    return out;\n"
	"  };\n"
	"  const compare = { localeCompare(that) {\n"
	"    const a = String(this).normalize('NFC'), b = String(that).normalize('NFC');\n"
	"    if (a === b) { return 0; }\n"
	"    const x = a[Symbol.iterator](), y = b[Symbol.iterator]();\n"
	"    for (;;) {\n"
	"      const p = x.next(), q = y.next();\n"
	"      if (p.done || q.done) { return p.done ? -1 : 1; }\n"
	"      if (p.value !== q.value) { return p.value.codePointAt(0) < q.value.codePointAt(0) ? -1 : 1; }\n"
	"    }\n"
	"  } }.localeCompare;\n"
	"  Object.defineProperty(String.prototype, 'localeCompare', { value: compare, writable: true, configurable: true, enumerable: false });\n"
	"  const isError = (value) => value instanceof Error || Object.prototype.toString.call(value) === '[object Error]';\n"
	"  return {\n"
	"    describe(value) {\n"
	"      if (isError(value)) {\n"
	"        const stack = typeof value.stack === 'string' ? value.stack : '';\n"
	"        return stack === '' ? String(value.message) : value.message + '\\n' + stack;\n"
	"      }\n"
	"      if (typeof value === 'object' && value !== null) { try { return JSON.stringify(value) ?? String(value); } catch { return String(value); } }\n"
	"      return String(value);\n"
	"    },\n"
	"    typeName(value) {\n"
	"      switch (typeof value) {\n"
	"        case 'boolean': return 'bool';\n"
	"        case 'number': return Number.isInteger(value) && value >= -2147483648 && value <= 2147483647 ? 'int' : 'float';\n"
	"        case 'bigint': return 'big_int';\n"
	"        case 'object': return value === null ? 'null' : 'object';\n"
	"      }\n"
	"      return typeof value;\n"
	"    },\n"
	"    finish: (done, namespace) => done.then(() => namespace),\n"
	"  };\n"
	"})()";

static handle run_script(az_vm *vm, handle context, const char *source, size_t length, const char *name) {
	uintptr_t origin[16];
	handle text = text_of(vm->isolate, source, length);
	if (!text) return NULL;
	v8__ScriptOrigin__CONSTRUCT(origin, name_of(vm->isolate, name), 0, 0, false, -1, NULL, false, false, false, NULL);
	handle script = v8__Script__Compile(context, text, origin);
	return script ? v8__Script__Run(script, context) : NULL;
}

az_vm *az_new(uintptr_t its_host, size_t heap_max) {
	if (v8__Isolate__CreateParams__SIZEOF() != sizeof(create_params)) return NULL;
	create_params params;
	v8__Isolate__CreateParams__CONSTRUCT(&params);
	v8__ResourceConstraints__ConfigureDefaultsFromHeapSize(&params.constraints, 0, heap_max);
	az_vm *vm = calloc(1, sizeof *vm);
	vm->host = its_host;
	vm->allocator = params.allocator = v8__ArrayBuffer__Allocator__NewDefaultAllocator();
	vm->isolate = v8__Isolate__New(&params);
	void *isolate = vm->isolate;
	v8__Isolate__SetData(isolate, 0, vm);
	v8__Isolate__SetMicrotasksPolicy(isolate, 0);
	v8__Isolate__SetHostImportModuleDynamicallyCallback(isolate, import_callback);
	v8__Isolate__Enter(isolate);
	uintptr_t handles[8];
	v8__HandleScope__CONSTRUCT(handles, isolate);
	handle context = v8__Context__New(isolate, NULL, NULL, NULL);
	vm->context = v8__Global__New(isolate, context);
	v8__Context__Enter(context);
	handle made = run_script(vm, context, helpers, sizeof helpers - 1, "<helpers>");
	bool ok = made != NULL;
	if (ok) {
		vm->describe = v8__Global__New(isolate, v8__Object__Get(made, context, name_of(isolate, "describe")));
		vm->type_name = v8__Global__New(isolate, v8__Object__Get(made, context, name_of(isolate, "typeName")));
		vm->finish = v8__Global__New(isolate, v8__Object__Get(made, context, name_of(isolate, "finish")));
		v8__Isolate__AddMessageListener(isolate, job_failed);
	}
	v8__Context__Exit(context);
	v8__HandleScope__DESTRUCT(handles);
	v8__Isolate__Exit(isolate);
	if (ok) return vm;
	az_free(vm);
	return NULL;
}

void az_free(az_vm *vm) {
	v8__Isolate__Enter(vm->isolate);
	while (vm->modules) {
		loaded *m = vm->modules;
		vm->modules = m->next;
		v8__Global__Reset(m->module);
		free(m->name);
		free(m);
	}
	if (vm->describe) {
		v8__Global__Reset(vm->describe);
		v8__Global__Reset(vm->type_name);
		v8__Global__Reset(vm->finish);
	}
	v8__Global__Reset(vm->context);
	v8__Isolate__Exit(vm->isolate);
	v8__Platform__NotifyIsolateShutdown(platform, vm->isolate);
	v8__Isolate__Dispose(vm->isolate);
	v8__ArrayBuffer__Allocator__DELETE(vm->allocator);
	free(vm);
}

static void failed(az_vm *vm, handle context, const attempt *outer, az_value *out) {
	describe(vm, context, v8__TryCatch__HasCaught(outer) ? v8__TryCatch__Exception(outer) : NULL, out);
}

void az_eval(az_vm *vm, const char *source, size_t length, bool is_module, az_value *out) {
	scope s;
	attempt outer;
	*out = (az_value){0};
	enter(vm, &s);
	v8__TryCatch__CONSTRUCT(&outer, vm->isolate);
	if (!is_module) {
		if (!run_script(vm, s.context, source, length, "<eval>")) failed(vm, s.context, &outer, out);
	} else {
		handle module = compile_module(vm, s.context, "<eval>", 6, source, length), promise = NULL;
		if (module && instantiate(module, s.context)) promise = v8__Module__Evaluate(module, s.context);
		if (!promise) {
			failed(vm, s.context, &outer, out);
		} else {
			v8__Isolate__PerformMicrotaskCheckpoint(vm->isolate);
			int state = v8__Promise__State(promise);
			if (state == PROMISE_PENDING) {
				set_text(out, AZ_ERROR, "the module did not finish");
			} else if (state == PROMISE_REJECTED) {
				describe(vm, s.context, v8__Promise__Result(promise), out);
			}
		}
	}
	v8__TryCatch__DESTRUCT(&outer);
	leave(vm, &s);
}

void az_call(az_vm *vm, const char *name, size_t name_length, const az_value *args, int count, az_value *out) {
	scope s;
	attempt outer;
	*out = (az_value){0};
	enter(vm, &s);
	v8__TryCatch__CONSTRUCT(&outer, vm->isolate);
	handle global = v8__Context__Global(s.context), arguments[ARGUMENTS_MAX];
	handle function = v8__Object__Get(global, s.context, v8__String__NewFromUtf8(vm->isolate, name, INTERNALIZED_STRING, (int)name_length));
	bool ok = function != NULL && count <= ARGUMENTS_MAX;
	for (int i = 0; ok && i < count; i++) ok = (arguments[i] = to_script(vm, s.context, &args[i])) != NULL;
	if (ok && !v8__Value__IsFunction(function)) {
		handle kind = v8__Function__Call(v8__Local__New(vm->isolate, vm->type_name), s.context, v8__Undefined(vm->isolate), 1, &function);
		size_t length = 0;
		char *text = kind ? copy_text(vm->isolate, kind, &length) : NULL;
		char message[128];
		snprintf(message, sizeof message, "Error converting from js '%s' into type 'function'", text ? text : "object");
		free(text);
		set_text(out, AZ_ERROR, message);
	} else if (!ok || !v8__Function__Call(function, s.context, global, count, arguments)) {
		failed(vm, s.context, &outer, out);
	}
	v8__TryCatch__DESTRUCT(&outer);
	leave(vm, &s);
}

void az_run_jobs(az_vm *vm) {
	scope s;
	enter(vm, &s);
	v8__Isolate__PerformMicrotaskCheckpoint(vm->isolate);
	while (v8__Platform__PumpMessageLoop(platform, vm->isolate, false)) v8__Isolate__PerformMicrotaskCheckpoint(vm->isolate);
	leave(vm, &s);
}
