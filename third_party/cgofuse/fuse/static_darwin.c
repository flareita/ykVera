// FUSE-T is linked statically (see host_cgo.go). cgofuse asks for these
// functions by name; referencing them here makes the linker take them out of
// libfuse-t.a.
#include <string.h>

#include <fuse.h>
#include <fuse_opt.h>

struct cgofuse_static_symbol {
	const char *name;
	void *address;
};

static const struct cgofuse_static_symbol cgofuse_static_symbols[] = {
	{ "fuse_main_real", (void *)fuse_main_real },
	{ "fuse_get_context", (void *)fuse_get_context },
	{ "fuse_opt_parse", (void *)fuse_opt_parse },
	{ "fuse_opt_free_args", (void *)fuse_opt_free_args },
};

void *cgofuse_static_symbol(const char *name)
{
	size_t i;
	for (i = 0; i < sizeof cgofuse_static_symbols / sizeof cgofuse_static_symbols[0]; i++)
		if (0 == strcmp(cgofuse_static_symbols[i].name, name))
			return cgofuse_static_symbols[i].address;
	return 0;
}
