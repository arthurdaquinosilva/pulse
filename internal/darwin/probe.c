//go:build darwin

// probe.c — see probe.h for an overview.

#include "probe.h"

#include <dispatch/dispatch.h>
#include <dlfcn.h>
#include <errno.h>
#include <signal.h>
#include <stdlib.h>
#include <string.h>

#include <libproc.h>
#include <mach/mach.h>
#include <mach/mach_host.h>
#include <mach/mach_time.h>
#include <mach/processor_info.h>
#include <sys/proc_info.h>
#include <sys/resource.h>
#include <sys/socket.h>
#include <sys/sysctl.h>

#include <net/if.h>
#include <net/if_dl.h>
#include <net/route.h>

#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/storage/IOBlockStorageDriver.h>
#include <notify.h>
#include <arpa/inet.h>
#include <netinet/in.h>
#include <stddef.h>
#include <sys/stat.h>
#include <sys/un.h>

// mach_host_self() hands out a new send right on every call; grab it once.
static mach_port_t g_host = MACH_PORT_NULL;
static mach_timebase_info_data_t g_timebase = {0, 0};

__attribute__((constructor)) static void pl_init(void) {
    g_host = mach_host_self();
    mach_timebase_info(&g_timebase);
    if (g_timebase.denom == 0) { // should never happen; be defensive
        g_timebase.numer = 1;
        g_timebase.denom = 1;
    }
}

// Mach absolute time ticks → nanoseconds. On Apple Silicon the timebase is
// 125/3 (a 24 MHz tick); on Intel it is 1/1. 128-bit math avoids overflow.
static inline uint64_t mach_to_ns(uint64_t t) {
    return (uint64_t)(((__uint128_t)t * g_timebase.numer) / g_timebase.denom);
}

// ---------------------------------------------------------------- CPU ----

int pl_cpu_ticks_read(pl_cpu_ticks *out, int max, int *n) {
    natural_t count = 0;
    processor_info_array_t info = NULL;
    mach_msg_type_number_t info_count = 0;

    kern_return_t kr = host_processor_info(g_host, PROCESSOR_CPU_LOAD_INFO,
                                           &count, &info, &info_count);
    if (kr != KERN_SUCCESS) return -1;

    processor_cpu_load_info_t load = (processor_cpu_load_info_t)info;
    int c = (int)count < max ? (int)count : max;
    for (int i = 0; i < c; i++) {
        out[i].user   = load[i].cpu_ticks[CPU_STATE_USER];
        out[i].system = load[i].cpu_ticks[CPU_STATE_SYSTEM];
        out[i].idle   = load[i].cpu_ticks[CPU_STATE_IDLE];
        out[i].nice   = load[i].cpu_ticks[CPU_STATE_NICE];
    }
    // The kernel allocated `info` in our address space; give it back.
    vm_deallocate(mach_task_self(), (vm_address_t)info,
                  info_count * sizeof(integer_t));
    *n = c;
    return 0;
}

static int cf_to_int(CFTypeRef ref, int *out) {
    if (!ref) return 0;
    if (CFGetTypeID(ref) == CFNumberGetTypeID()) {
        return CFNumberGetValue((CFNumberRef)ref, kCFNumberIntType, out) ? 1 : 0;
    }
    if (CFGetTypeID(ref) == CFDataGetTypeID() && CFDataGetLength((CFDataRef)ref) >= 4) {
        uint32_t v;
        memcpy(&v, CFDataGetBytePtr((CFDataRef)ref), sizeof(v));
        *out = (int)v;
        return 1;
    }
    return 0;
}

int pl_cpu_clusters(char *types, int *ids, int max) {
    io_registry_entry_t cpus =
        IORegistryEntryFromPath(kIOMainPortDefault, "IODeviceTree:/cpus");
    if (cpus == MACH_PORT_NULL) return -1;

    io_iterator_t it = MACH_PORT_NULL;
    if (IORegistryEntryGetChildIterator(cpus, kIODeviceTreePlane, &it) != KERN_SUCCESS) {
        IOObjectRelease(cpus);
        return -1;
    }

    memset(types, 0, (size_t)max);
    for (int i = 0; i < max; i++) ids[i] = -1;
    int found = 0;
    io_object_t child;
    while ((child = IOIteratorNext(it)) != MACH_PORT_NULL) {
        CFTypeRef id_ref = IORegistryEntryCreateCFProperty(
            child, CFSTR("logical-cpu-id"), kCFAllocatorDefault, 0);
        CFTypeRef ct_ref = IORegistryEntryCreateCFProperty(
            child, CFSTR("cluster-type"), kCFAllocatorDefault, 0);
        // cluster-id restarts on each die of a multi-die chip;
        // logical-cluster-id does not.
        CFTypeRef cl_ref = IORegistryEntryCreateCFProperty(
            child, CFSTR("logical-cluster-id"), kCFAllocatorDefault, 0);

        int id = -1;
        cf_to_int(id_ref, &id);
        char type = '?';
        if (ct_ref && CFGetTypeID(ct_ref) == CFDataGetTypeID() &&
            CFDataGetLength((CFDataRef)ct_ref) > 0) {
            type = (char)CFDataGetBytePtr((CFDataRef)ct_ref)[0];
        }
        if (id >= 0 && id < max) {
            types[id] = type;
            cf_to_int(cl_ref, &ids[id]);
            if (id + 1 > found) found = id + 1;
        }
        if (id_ref) CFRelease(id_ref);
        if (ct_ref) CFRelease(ct_ref);
        if (cl_ref) CFRelease(cl_ref);
        IOObjectRelease(child);
    }
    IOObjectRelease(it);
    IOObjectRelease(cpus);
    return found > 0 ? found : -1;
}

// ------------------------------------------------------------- Memory ----

int pl_vm_read(pl_vm *out) {
    memset(out, 0, sizeof(*out));

    vm_size_t page_size = 0;
    if (host_page_size(g_host, &page_size) != KERN_SUCCESS) return -1;
    out->page_size = page_size;

    vm_statistics64_data_t vm;
    mach_msg_type_number_t count = HOST_VM_INFO64_COUNT;
    if (host_statistics64(g_host, HOST_VM_INFO64, (host_info64_t)&vm, &count) != KERN_SUCCESS)
        return -1;

    out->free_count        = vm.free_count;
    out->active_count      = vm.active_count;
    out->inactive_count    = vm.inactive_count;
    out->speculative_count = vm.speculative_count;
    out->wire_count        = vm.wire_count;
    out->compressor_count  = vm.compressor_page_count;
    out->purgeable_count   = vm.purgeable_count;
    out->external_count    = vm.external_page_count;
    out->internal_count    = vm.internal_page_count;
    out->throttled_count   = vm.throttled_count;
    out->compressed_count  = vm.total_uncompressed_pages_in_compressor;

    out->faults         = vm.faults;
    out->cow_faults     = vm.cow_faults;
    out->pageins        = vm.pageins;
    out->pageouts       = vm.pageouts;
    out->swapins        = vm.swapins;
    out->swapouts       = vm.swapouts;
    out->compressions   = vm.compressions;
    out->decompressions = vm.decompressions;

    uint64_t memsize = 0;
    size_t len = sizeof(memsize);
    if (sysctlbyname("hw.memsize", &memsize, &len, NULL, 0) == 0) out->total_bytes = memsize;

    struct xsw_usage swap;
    len = sizeof(swap);
    if (sysctlbyname("vm.swapusage", &swap, &len, NULL, 0) == 0) {
        out->swap_total = swap.xsu_total;
        out->swap_used  = swap.xsu_used;
    }

    int32_t level = -1;
    len = sizeof(level);
    if (sysctlbyname("kern.memorystatus_level", &level, &len, NULL, 0) != 0) level = -1;
    out->pressure_available = level;

    int32_t state = 0;
    len = sizeof(state);
    if (sysctlbyname("kern.memorystatus_vm_pressure_level", &state, &len, NULL, 0) != 0) state = 0;
    out->pressure_state = state;
    return 0;
}

int pl_loadavg(double out[3]) {
    return getloadavg(out, 3) == 3 ? 0 : -1;
}

// ----------------------------------------------------------- Processes ---

static void copy_name(char *dst, size_t dstlen, const char *name, const char *comm) {
    const char *src = (name && name[0]) ? name : comm;
    if (!src) src = "";
    strlcpy(dst, src, dstlen);
}

static void fill_bsd(pl_proc *p, const struct proc_bsdinfo *b) {
    p->ppid       = (int32_t)b->pbi_ppid;
    p->uid        = b->pbi_uid;
    p->status     = b->pbi_status;
    p->nice       = b->pbi_nice;
    p->start_sec  = b->pbi_start_tvsec;
    p->start_usec = b->pbi_start_tvusec;
    copy_name(p->name, sizeof(p->name), b->pbi_name, b->pbi_comm);
    p->flags |= PL_PROC_HAS_BSD;
}

static void fill_task(pl_proc *p, const struct proc_taskinfo *t) {
    p->user_ns         = mach_to_ns(t->pti_total_user);
    p->system_ns       = mach_to_ns(t->pti_total_system);
    p->rss             = t->pti_resident_size;
    p->vsize           = t->pti_virtual_size;
    p->threads         = (uint32_t)t->pti_threadnum;
    p->running_threads = (uint32_t)t->pti_numrunning;
    p->priority        = t->pti_priority;
    p->faults          = (uint64_t)t->pti_faults;
    p->pageins         = (uint64_t)t->pti_pageins;
    p->csw             = (uint64_t)t->pti_csw;
    p->syscalls_mach   = (uint64_t)t->pti_syscalls_mach;
    p->syscalls_unix   = (uint64_t)t->pti_syscalls_unix;
    p->flags |= PL_PROC_HAS_TASK;
}

static void read_one(pid_t pid, pl_proc *p) {
    memset(p, 0, sizeof(*p));
    p->pid = pid;

    // One call returns both BSD and Mach task info, but only for processes we
    // are allowed to inspect (same uid, or when running as root).
    struct proc_taskallinfo tai;
    int r = proc_pidinfo(pid, PROC_PIDTASKALLINFO, 0, &tai, sizeof(tai));
    if (r == (int)sizeof(tai)) {
        fill_bsd(p, &tai.pbsd);
        fill_task(p, &tai.ptinfo);
    } else {
        struct proc_bsdinfo bi;
        r = proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &bi, sizeof(bi));
        if (r == (int)sizeof(bi)) {
            fill_bsd(p, &bi);
        } else {
            struct proc_bsdshortinfo si;
            r = proc_pidinfo(pid, PROC_PIDT_SHORTBSDINFO, 0, &si, sizeof(si));
            if (r == (int)sizeof(si)) {
                p->ppid   = (int32_t)si.pbsi_ppid;
                p->uid    = si.pbsi_uid;
                p->status = si.pbsi_status;
                copy_name(p->name, sizeof(p->name), NULL, si.pbsi_comm);
                p->flags |= PL_PROC_HAS_BSD;
            }
        }
    }

    struct rusage_info_v6 ri;
    if (proc_pid_rusage(pid, RUSAGE_INFO_V6, (rusage_info_t *)&ri) == 0) {
        p->footprint    = ri.ri_phys_footprint;
        p->disk_read    = ri.ri_diskio_bytesread;
        p->disk_written = ri.ri_diskio_byteswritten;
        p->instructions = ri.ri_instructions;
        p->cycles       = ri.ri_cycles;
        p->energy_nj    = ri.ri_energy_nj;
        p->flags |= PL_PROC_HAS_RUSAGE;
    }
}

int pl_procs_read(pl_proc *out, int max) {
    int cap = 4096;
    pid_t *pids = NULL;
    int n = 0;
    for (;;) {
        pid_t *grown = realloc(pids, (size_t)cap * sizeof(pid_t));
        if (!grown) { free(pids); return -1; }
        pids = grown;
        int bytes = proc_listpids(PROC_ALL_PIDS, 0, pids, cap * (int)sizeof(pid_t));
        if (bytes <= 0) { free(pids); return -1; }
        n = bytes / (int)sizeof(pid_t);
        if (n < cap) break;
        cap *= 2; // buffer was full: the process table may be larger
    }

    int w = 0;
    for (int i = 0; i < n && w < max; i++) {
        if (pids[i] < 0) continue;
        if (pids[i] == 0 && i > 0) continue; // trailing zero padding
        read_one(pids[i], &out[w]);
        if (out[w].flags == 0) continue;     // exited between list and read
        w++;
    }
    free(pids);
    return w;
}

int pl_proc_path(int pid, char *buf, int buflen) {
    return proc_pidpath(pid, buf, (uint32_t)buflen);
}

// ------------------------------------------------------------- Network ---

int pl_net_read(pl_netif *out, int max) {
    int mib[6] = {CTL_NET, PF_ROUTE, 0, 0, NET_RT_IFLIST2, 0};
    size_t len = 0;
    char *buf = NULL;

    // The table can grow between the size probe and the read; retry.
    for (int attempt = 0; attempt < 4; attempt++) {
        if (sysctl(mib, 6, NULL, &len, NULL, 0) != 0) return -1;
        len += len / 8 + 512;
        buf = malloc(len);
        if (!buf) return -1;
        if (sysctl(mib, 6, buf, &len, NULL, 0) == 0) break;
        free(buf);
        buf = NULL;
        if (errno != ENOMEM) return -1;
    }
    if (!buf) return -1;

    int w = 0;
    for (char *p = buf; p + sizeof(struct if_msghdr) <= buf + len && w < max;) {
        struct if_msghdr *ifm = (struct if_msghdr *)p;
        if (ifm->ifm_msglen == 0) break;
        if (ifm->ifm_type == RTM_IFINFO2) {
            struct if_msghdr2 *if2 = (struct if_msghdr2 *)p;
            struct sockaddr_dl *sdl = (struct sockaddr_dl *)(if2 + 1);
            pl_netif *o = &out[w];
            memset(o, 0, sizeof(*o));
            size_t nlen = sdl->sdl_nlen < sizeof(o->name) - 1 ? sdl->sdl_nlen : sizeof(o->name) - 1;
            memcpy(o->name, sdl->sdl_data, nlen);
            o->flags    = (uint32_t)if2->ifm_flags;
            o->ibytes   = if2->ifm_data.ifi_ibytes;
            o->obytes   = if2->ifm_data.ifi_obytes;
            o->ipackets = if2->ifm_data.ifi_ipackets;
            o->opackets = if2->ifm_data.ifi_opackets;
            o->ierrors  = if2->ifm_data.ifi_ierrors;
            o->oerrors  = if2->ifm_data.ifi_oerrors;
            w++;
        }
        p += ifm->ifm_msglen;
    }
    free(buf);
    return w;
}

// ---------------------------------------------------------------- Disk ---

static uint64_t dict_u64(CFDictionaryRef d, CFStringRef key) {
    CFNumberRef n = (CFNumberRef)CFDictionaryGetValue(d, key);
    int64_t v = 0;
    if (n && CFGetTypeID(n) == CFNumberGetTypeID())
        CFNumberGetValue(n, kCFNumberSInt64Type, &v);
    return (uint64_t)v;
}

int pl_disk_read(pl_disk *out) {
    memset(out, 0, sizeof(*out));
    io_iterator_t it = MACH_PORT_NULL;
    // IOServiceGetMatchingServices consumes the matching dictionary.
    if (IOServiceGetMatchingServices(kIOMainPortDefault,
                                     IOServiceMatching(kIOBlockStorageDriverClass),
                                     &it) != KERN_SUCCESS)
        return -1;

    io_object_t drive;
    while ((drive = IOIteratorNext(it)) != MACH_PORT_NULL) {
        CFDictionaryRef stats = (CFDictionaryRef)IORegistryEntryCreateCFProperty(
            drive, CFSTR(kIOBlockStorageDriverStatisticsKey), kCFAllocatorDefault, 0);
        if (stats) {
            if (CFGetTypeID(stats) == CFDictionaryGetTypeID()) {
                out->bytes_read    += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsBytesReadKey));
                out->bytes_written += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsBytesWrittenKey));
                out->reads         += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsReadsKey));
                out->writes        += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsWritesKey));
                out->read_time_ns  += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsTotalReadTimeKey));
                out->write_time_ns += dict_u64(stats, CFSTR(kIOBlockStorageDriverStatisticsTotalWriteTimeKey));
            }
            CFRelease(stats);
        }
        IOObjectRelease(drive);
    }
    IOObjectRelease(it);
    return 0;
}

// --------------------------------------------------------------- Power ---
//
// IOReport is the private framework behind powermetrics(1) and Activity
// Monitor's energy figures. It has no public header, so the few functions
// used are declared here. A "subscription" selects a set of channels; each
// sample is a dictionary of counters, and IOReportCreateSamplesDelta
// subtracts two samples. Which channels exist depends on the chip and the
// OS: M1–M4 publish CPU, GPU, ANE and DRAM energy without root, while
// newer chips may publish only some of them.

typedef struct IOReportSubscription *IOReportSubscriptionRef;
extern CFDictionaryRef IOReportCopyChannelsInGroup(CFStringRef group, CFStringRef subgroup,
                                                   uint64_t a, uint64_t b, uint64_t c);
extern IOReportSubscriptionRef IOReportCreateSubscription(void *a, CFMutableDictionaryRef desired,
                                                          CFMutableDictionaryRef *subscribed,
                                                          uint64_t channel_id, CFTypeRef b);
extern CFDictionaryRef IOReportCreateSamples(IOReportSubscriptionRef sub,
                                             CFMutableDictionaryRef channels, CFTypeRef a);
extern CFDictionaryRef IOReportCreateSamplesDelta(CFDictionaryRef prev, CFDictionaryRef cur, CFTypeRef a);
extern int64_t IOReportSimpleGetIntegerValue(CFDictionaryRef item, int32_t idx);
extern CFStringRef IOReportChannelGetChannelName(CFDictionaryRef item);
extern CFStringRef IOReportChannelGetUnitLabel(CFDictionaryRef item);

static int g_ior_state = 0; // 0 untried, 1 ready, -1 unavailable
static IOReportSubscriptionRef g_ior_sub = NULL;
static CFMutableDictionaryRef g_ior_channels = NULL;
static CFDictionaryRef g_ior_prev = NULL;
static uint64_t g_energy[4]; // cpu, gpu, ane, dram, nJ
static uint32_t g_energy_has = 0;

static void ior_init(void) {
    g_ior_state = -1;
    CFDictionaryRef ch = IOReportCopyChannelsInGroup(CFSTR("Energy Model"), NULL, 0, 0, 0);
    if (!ch) return;
    CFMutableDictionaryRef desired = CFDictionaryCreateMutableCopy(kCFAllocatorDefault, 0, ch);
    CFRelease(ch);
    if (!desired) return;
    g_ior_sub = IOReportCreateSubscription(NULL, desired, &g_ior_channels, 0, NULL);
    CFRelease(desired);
    if (!g_ior_sub || !g_ior_channels) return;
    g_ior_prev = IOReportCreateSamples(g_ior_sub, g_ior_channels, NULL);
    if (g_ior_prev) g_ior_state = 1;
}

static int str_eq(CFStringRef s, const char *lit) {
    char buf[64];
    return s && CFStringGetCString(s, buf, sizeof(buf), kCFStringEncodingUTF8) && strcmp(buf, lit) == 0;
}

static int str_prefix(CFStringRef s, const char *lit) {
    char buf[64];
    return s && CFStringGetCString(s, buf, sizeof(buf), kCFStringEncodingUTF8) &&
           strncmp(buf, lit, strlen(lit)) == 0;
}

// Energy channels report in mJ, µJ or nJ, even within one chip.
static uint64_t to_nj(int64_t v, CFStringRef unit) {
    if (v <= 0) return 0;
    if (str_eq(unit, "mJ")) return (uint64_t)v * 1000000;
    if (str_eq(unit, "uJ") || str_eq(unit, "\xc2\xb5J")) return (uint64_t)v * 1000;
    return (uint64_t)v; // nJ
}

static void ior_sample(void) {
    CFDictionaryRef cur = IOReportCreateSamples(g_ior_sub, g_ior_channels, NULL);
    if (!cur) return;
    CFDictionaryRef delta = IOReportCreateSamplesDelta(g_ior_prev, cur, NULL);
    CFRelease(g_ior_prev);
    g_ior_prev = cur;
    if (!delta) return;
    CFArrayRef items = CFDictionaryGetValue(delta, CFSTR("IOReportChannels"));
    if (items && CFGetTypeID(items) == CFArrayGetTypeID()) {
        for (CFIndex i = 0; i < CFArrayGetCount(items); i++) {
            CFDictionaryRef item = CFArrayGetValueAtIndex(items, i);
            CFStringRef name = IOReportChannelGetChannelName(item);
            int d = -1;
            // Aggregate channels only: per-cluster ones (ECPU, PCPU...)
            // are already included in "CPU Energy".
            if (str_eq(name, "CPU Energy")) d = 0;
            else if (str_eq(name, "GPU Energy")) d = 1;
            else if (str_prefix(name, "ANE")) d = 2;
            else if (str_prefix(name, "DRAM")) d = 3;
            if (d < 0) continue;
            g_energy[d] += to_nj(IOReportSimpleGetIntegerValue(item, 0), IOReportChannelGetUnitLabel(item));
            g_energy_has |= 1u << d;
        }
    }
    CFRelease(delta);
}

// The System Management Controller measures power at the board's supply.
// Its user client takes a fixed 80-byte struct; selector 2 is "call", and
// within it command 9 reads a key's type and 5 reads its value.

typedef struct {
    uint32_t key;
    uint8_t  vers[6];
    uint8_t  plimit[16];
    struct { uint32_t size, type; uint8_t attr; } info;
    uint8_t  result, status, cmd;
    uint32_t data32;
    uint8_t  bytes[32];
} pl_smc_msg;

_Static_assert(sizeof(pl_smc_msg) == 80, "SMC message must be 80 bytes");

static io_connect_t g_smc = MACH_PORT_NULL;
static int g_smc_state = 0;

static uint32_t fourcc(const char *s) {
    return ((uint32_t)s[0] << 24) | ((uint32_t)s[1] << 16) | ((uint32_t)s[2] << 8) | (uint32_t)s[3];
}

static int smc_call(pl_smc_msg *in, pl_smc_msg *out) {
    size_t n = sizeof(*out);
    memset(out, 0, sizeof(*out));
    return IOConnectCallStructMethod(g_smc, 2, in, sizeof(*in), out, &n) == KERN_SUCCESS && out->result == 0;
}

static int smc_float(const char *key, double *v) {
    pl_smc_msg in, out;
    memset(&in, 0, sizeof(in));
    in.key = fourcc(key);
    in.cmd = 9;
    if (!smc_call(&in, &out) || out.info.type != fourcc("flt ") || out.info.size != 4) return 0;
    in.info.size = out.info.size;
    in.cmd = 5;
    if (!smc_call(&in, &out)) return 0;
    float f;
    memcpy(&f, out.bytes, sizeof(f));
    if (!(f >= 0 && f < 10000)) return 0; // also rejects NaN
    *v = f;
    return 1;
}

static void smc_init(void) {
    g_smc_state = -1;
    io_service_t svc = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSMC"));
    if (svc == MACH_PORT_NULL) return;
    kern_return_t kr = IOServiceOpen(svc, mach_task_self(), 0, &g_smc);
    IOObjectRelease(svc);
    if (kr == KERN_SUCCESS) g_smc_state = 1;
}

int pl_power_read(pl_power *out) {
    memset(out, 0, sizeof(*out));
    if (g_ior_state == 0) ior_init();
    if (g_ior_state == 1) ior_sample();
    out->cpu_nj  = g_energy[0];
    out->gpu_nj  = g_energy[1];
    out->ane_nj  = g_energy[2];
    out->dram_nj = g_energy[3];
    out->has = g_energy_has;

    if (g_smc_state == 0) smc_init();
    if (g_smc_state == 1 && smc_float("PSTR", &out->system_w)) out->has |= PL_PW_SYSTEM;
    return out->has ? 0 : -1;
}

// ----------------------------------------------------------------- GPU ---

static int dict_int(CFDictionaryRef d, CFStringRef key, int64_t *v) {
    CFNumberRef n = (CFNumberRef)CFDictionaryGetValue(d, key);
    return n && CFGetTypeID(n) == CFNumberGetTypeID() && CFNumberGetValue(n, kCFNumberSInt64Type, v);
}

int pl_gpu_read(pl_gpu *out) {
    memset(out, 0, sizeof(*out));
    io_iterator_t it = MACH_PORT_NULL;
    if (IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOAccelerator"), &it) != KERN_SUCCESS)
        return -1;
    int found = -1;
    io_object_t gpu;
    while ((gpu = IOIteratorNext(it)) != MACH_PORT_NULL) {
        if (found == 0) {
            IOObjectRelease(gpu);
            continue;
        }
        CFDictionaryRef st = (CFDictionaryRef)IORegistryEntryCreateCFProperty(
            gpu, CFSTR("PerformanceStatistics"), kCFAllocatorDefault, 0);
        if (st && CFGetTypeID(st) == CFDictionaryGetTypeID()) {
            int64_t util = 0, mem = 0;
            if (dict_int(st, CFSTR("Device Utilization %"), &util)) {
                out->util = (int32_t)(util < 0 ? 0 : util > 100 ? 100 : util);
                if (dict_int(st, CFSTR("In use system memory"), &mem) && mem > 0) out->mem_used = (uint64_t)mem;
                CFStringRef model = (CFStringRef)IORegistryEntryCreateCFProperty(
                    gpu, CFSTR("model"), kCFAllocatorDefault, 0);
                if (model && CFGetTypeID(model) == CFStringGetTypeID())
                    CFStringGetCString(model, out->name, sizeof(out->name), kCFStringEncodingUTF8);
                if (model) CFRelease(model);
                found = 0;
            }
        }
        if (st) CFRelease(st);
        IOObjectRelease(gpu);
    }
    IOObjectRelease(it);
    return found;
}

// --------------------------------------------------------------- clocks ---

// IOReport state channels: each sample holds, per state, the time spent in
// it (residency). The performance states of a core are named VxPy, where x
// counts up from the slowest voltage/frequency step; IDLE (and on some
// chips DOWN or OFF) are the times the core was not running.
extern int32_t IOReportStateGetCount(CFDictionaryRef item);
extern CFStringRef IOReportStateGetNameForIndex(CFDictionaryRef item, int32_t idx);
extern int64_t IOReportStateGetResidency(CFDictionaryRef item, int32_t idx);

#define PL_CLK_MAX_CORES 256

static IOReportSubscriptionRef g_clk_sub = NULL;
static CFMutableDictionaryRef g_clk_channels = NULL;
static CFDictionaryRef g_clk_prev = NULL;
static int g_clk_state = 0; // 0 untried, 1 ready, -1 unavailable
static pl_clock_core g_clk[PL_CLK_MAX_CORES];
static int g_clk_n = 0;

static void clk_init(void) {
    g_clk_state = -1;
    CFDictionaryRef ch = IOReportCopyChannelsInGroup(CFSTR("CPU Stats"), CFSTR("CPU Core Performance States"), 0, 0, 0);
    if (!ch) return;
    CFMutableDictionaryRef desired = CFDictionaryCreateMutableCopy(NULL, 0, ch);
    CFRelease(ch);
    g_clk_sub = IOReportCreateSubscription(NULL, desired, &g_clk_channels, 0, NULL);
    CFRelease(desired);
    if (!g_clk_sub || !g_clk_channels) return;
    g_clk_prev = IOReportCreateSamples(g_clk_sub, g_clk_channels, NULL);
    if (g_clk_prev) g_clk_state = 1;
}

// The cluster letter of a core channel such as "PACC0_MCPU2": the letter
// just before "CPU" in the part after the last underscore.
static char clk_kind(const char *name) {
    const char *u = strrchr(name, '_');
    const char *p = strstr(u ? u : name, "CPU");
    return (p && p > (u ? u + 1 : name)) ? p[-1] : '?';
}

static void clk_sample(void) {
    CFDictionaryRef cur = IOReportCreateSamples(g_clk_sub, g_clk_channels, NULL);
    if (!cur) return;
    CFDictionaryRef delta = IOReportCreateSamplesDelta(g_clk_prev, cur, NULL);
    CFRelease(g_clk_prev);
    g_clk_prev = cur;
    if (!delta) return;
    CFArrayRef items = CFDictionaryGetValue(delta, CFSTR("IOReportChannels"));
    int n = 0;
    if (items) {
        for (CFIndex i = 0; i < CFArrayGetCount(items) && n < PL_CLK_MAX_CORES; i++) {
            CFDictionaryRef item = CFArrayGetValueAtIndex(items, i);
            char name[64] = "";
            CFStringRef cn = IOReportChannelGetChannelName(item);
            if (!cn || !CFStringGetCString(cn, name, sizeof(name), kCFStringEncodingUTF8)) continue;
            if (!strstr(name, "CPU")) continue;
            pl_clock_core *c = &g_clk[n];
            c->kind = clk_kind(name);
            int32_t states = IOReportStateGetCount(item);
            int steps = 0;
            for (int32_t k = 0; k < states && steps < PL_CLK_MAX_STEPS; k++) {
                char sn[32] = "";
                CFStringRef r = IOReportStateGetNameForIndex(item, k);
                if (!r || !CFStringGetCString(r, sn, sizeof(sn), kCFStringEncodingUTF8)) continue;
                if (sn[0] != 'V' || sn[1] < '0' || sn[1] > '9') continue; // IDLE, DOWN, OFF
                int64_t res = IOReportStateGetResidency(item, k);
                if (res > 0) c->ticks[steps] += (uint64_t)res;
                steps++;
            }
            c->nsteps = steps;
            n++;
        }
    }
    g_clk_n = n;
    CFRelease(delta);
}

int pl_clocks_read(pl_clock_core *out, int max) {
    if (g_clk_state == 0) clk_init();
    if (g_clk_state != 1) return -1;
    clk_sample();
    int n = g_clk_n < max ? g_clk_n : max;
    memcpy(out, g_clk, (size_t)n * sizeof(*out));
    return n > 0 ? n : -1;
}

int pl_freq_tables(pl_freq_table *out, int max) {
    io_iterator_t it;
    if (IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("AppleARMIODevice"), &it) != KERN_SUCCESS)
        return -1;
    int n = 0;
    io_object_t dev;
    while ((dev = IOIteratorNext(it)) != MACH_PORT_NULL) {
        // The power manager's node is "pmgr" on some chips and a child of it
        // on others: look for the tables rather than the name.
        CFTypeRef probe = IORegistryEntryCreateCFProperty(dev, CFSTR("voltage-states1-sram"), NULL, 0);
        if (!probe) probe = IORegistryEntryCreateCFProperty(dev, CFSTR("voltage-states5-sram"), NULL, 0);
        if (probe && n == 0) {
            for (int id = 0; id < 64 && n < max; id++) {
                char key[40];
                snprintf(key, sizeof(key), "voltage-states%d-sram", id);
                CFStringRef k = CFStringCreateWithCString(NULL, key, kCFStringEncodingUTF8);
                CFTypeRef v = IORegistryEntryCreateCFProperty(dev, k, NULL, 0);
                CFRelease(k);
                if (!v) continue;
                if (CFGetTypeID(v) == CFDataGetTypeID()) {
                    CFIndex len = CFDataGetLength(v);
                    const uint8_t *b = CFDataGetBytePtr(v);
                    pl_freq_table *t = &out[n];
                    t->id = id;
                    t->n = 0;
                    // Pairs of little-endian uint32: frequency, then voltage.
                    for (CFIndex off = 0; off + 8 <= len && t->n < PL_CLK_MAX_STEPS; off += 8) {
                        uint32_t f;
                        memcpy(&f, b + off, 4);
                        t->freq[t->n++] = f;
                    }
                    if (t->n > 0) n++;
                }
                CFRelease(v);
            }
        }
        if (probe) CFRelease(probe);
        IOObjectRelease(dev);
    }
    IOObjectRelease(it);
    return n;
}

// -------------------------------------------------------------- thermal ---

#define PL_MAX_SENSORS 512

typedef struct { uint32_t key; uint32_t size; float last; } smc_key;
static smc_key g_temps[PL_MAX_SENSORS];
static int g_ntemps = -1; // -1 until the key list has been read
static int g_temp_next = 0; // where the next round-robin refresh starts

// Each SMC read costs about 100 µs, and a Mac has dozens of sensors that
// change over seconds, not milliseconds: after a first full read, each
// call refreshes this many sensors in turn and reuses the others' last
// values.
#define PL_SENSORS_PER_READ 8

static int smc_read_raw(uint32_t key, uint32_t size, uint8_t *bytes) {
    pl_smc_msg in, out;
    memset(&in, 0, sizeof(in));
    in.key = key;
    in.info.size = size;
    in.cmd = 5;
    if (!smc_call(&in, &out)) return 0;
    memcpy(bytes, out.bytes, size < 32 ? size : 32);
    return 1;
}

static int smc_info(uint32_t key, uint32_t *size, uint32_t *type) {
    pl_smc_msg in, out;
    memset(&in, 0, sizeof(in));
    in.key = key;
    in.cmd = 9;
    if (!smc_call(&in, &out)) return 0;
    *size = out.info.size;
    *type = out.info.type;
    return 1;
}

// Lists every float temperature key ('T...') once: there are a few
// thousand keys, too many to walk on every sample.
static void smc_find_temps(void) {
    g_ntemps = 0;
    uint32_t size, type;
    uint8_t b[32];
    if (!smc_info(fourcc("#KEY"), &size, &type) || !smc_read_raw(fourcc("#KEY"), size, b)) return;
    uint32_t nkeys = ((uint32_t)b[0] << 24) | ((uint32_t)b[1] << 16) | ((uint32_t)b[2] << 8) | b[3];
    for (uint32_t i = 0; i < nkeys && i < 10000 && g_ntemps < PL_MAX_SENSORS; i++) {
        pl_smc_msg in, out;
        memset(&in, 0, sizeof(in));
        in.cmd = 8; // the key at an index
        in.data32 = i;
        if (!smc_call(&in, &out)) continue;
        uint32_t key = out.key;
        if ((key >> 24) != 'T') continue;
        if (!smc_info(key, &size, &type) || type != fourcc("flt ") || size != 4) continue;
        g_temps[g_ntemps].key = key;
        g_temps[g_ntemps].size = size;
        g_ntemps++;
    }
}

static int has_prefix(const char *prefixes, uint32_t key) {
    char a = (char)(key >> 24), b = (char)(key >> 16);
    for (const char *p = prefixes; p[0] && p[1]; p += 2)
        if (p[0] == a && p[1] == b) return 1;
    return 0;
}

static void sensor_refresh(int i) {
    uint8_t b[32];
    float f = 0;
    if (smc_read_raw(g_temps[i].key, 4, b)) memcpy(&f, b, sizeof(f));
    g_temps[i].last = f;
}

int pl_sensors_read(const char *prefixes, pl_sensor *out, int max) {
    if (g_smc_state == 0) smc_init();
    if (g_smc_state != 1) return -1;
    if (g_ntemps < 0) {
        smc_find_temps();
        // Keep only the families asked for, then read them all once.
        int k = 0;
        for (int i = 0; i < g_ntemps; i++)
            if (has_prefix(prefixes, g_temps[i].key)) g_temps[k++] = g_temps[i];
        g_ntemps = k;
        for (int i = 0; i < g_ntemps; i++) sensor_refresh(i);
    } else if (g_ntemps > 0) {
        for (int r = 0; r < PL_SENSORS_PER_READ && r < g_ntemps; r++) {
            sensor_refresh(g_temp_next);
            g_temp_next = (g_temp_next + 1) % g_ntemps;
        }
    }
    int n = 0;
    for (int i = 0; i < g_ntemps && n < max; i++) {
        float f = g_temps[i].last;
        if (!(f > 0 && f < 150)) continue; // unpopulated sensors read 0 or garbage
        uint32_t k = g_temps[i].key;
        out[n].key[0] = (char)(k >> 24);
        out[n].key[1] = (char)(k >> 16);
        out[n].key[2] = (char)(k >> 8);
        out[n].key[3] = (char)k;
        out[n].key[4] = 0;
        out[n].celsius = f;
        n++;
    }
    return n;
}

// Fans: how many and their ranges are read once; each call then reads only
// the current speeds (F<n>Ac), one SMC call each.
static int g_nfans = -1;
static pl_fan g_fans[10];

int pl_fans_read(pl_fan *out, int max) {
    if (g_smc_state == 0) smc_init();
    if (g_smc_state != 1) return -1;
    if (g_nfans < 0) {
        uint32_t size, type;
        uint8_t b[32];
        int count = 0;
        if (smc_info(fourcc("FNum"), &size, &type) && size == 1 && smc_read_raw(fourcc("FNum"), 1, b)) count = b[0];
        g_nfans = count < 10 ? count : 10;
        for (int i = 0; i < g_nfans; i++) {
            char key[5];
            g_fans[i].min_rpm = g_fans[i].max_rpm = 0;
            snprintf(key, sizeof(key), "F%dMn", i);
            smc_float(key, &g_fans[i].min_rpm);
            snprintf(key, sizeof(key), "F%dMx", i);
            smc_float(key, &g_fans[i].max_rpm);
        }
    }
    int n = 0;
    for (int i = 0; i < g_nfans && n < max; i++) {
        char key[5];
        uint8_t b[32];
        float f;
        snprintf(key, sizeof(key), "F%dAc", i);
        if (!smc_read_raw(fourcc(key), 4, b)) continue;
        memcpy(&f, b, sizeof(f));
        if (!(f >= 0 && f < 100000)) continue;
        out[n] = g_fans[i];
        out[n].rpm = f;
        n++;
    }
    return n;
}

static int g_tp_token = -1;

int pl_thermal_pressure(void) {
    if (g_tp_token == -1 && notify_register_check("com.apple.system.thermalpressurelevel", &g_tp_token) != NOTIFY_STATUS_OK) {
        g_tp_token = -2;
    }
    if (g_tp_token < 0) return -1;
    uint64_t state = 0;
    if (notify_get_state(g_tp_token, &state) != NOTIFY_STATUS_OK) return -1;
    return (int)state;
}

// ------------------------------------------------------------- inspect

// Not in the public SDK headers; stable in XNU's proc_info since macOS 12.
#define PL_PROC_PIDLISTTHREADIDS 28
#define PL_PROC_PIDTHREADCOUNTS  34

typedef struct {
    uint64_t instructions, cycles, user_mach, system_mach, energy_nj;
} pl_ptc_data;

typedef struct {
    uint16_t    len;
    uint16_t    reserved0;
    uint32_t    reserved1;
    pl_ptc_data counts[PL_THREAD_LEVELS];
} pl_ptc;

int pl_threads_read(int pid, pl_thread *out, int max) {
    if (max <= 0) return 0;
    int cap = max;
    uint64_t *tids = calloc((size_t)cap, sizeof(uint64_t));
    if (!tids) return -1;
    int bytes = proc_pidinfo(pid, PL_PROC_PIDLISTTHREADIDS, 0, tids, cap * (int)sizeof(uint64_t));
    if (bytes <= 0) {
        int e = errno;
        free(tids);
        errno = e ? e : ESRCH;
        return -1;
    }
    int nt = bytes / (int)sizeof(uint64_t);
    mach_timebase_info_data_t tb;
    mach_timebase_info(&tb);
    int out_n = 0;
    for (int i = 0; i < nt && out_n < max; i++) {
        struct proc_threadinfo ti;
        if (proc_pidinfo(pid, PROC_PIDTHREADID64INFO, tids[i], &ti, sizeof(ti)) != (int)sizeof(ti)) continue;
        pl_thread *t = &out[out_n++];
        memset(t, 0, sizeof(*t));
        t->tid = tids[i];
        strlcpy(t->name, ti.pth_name, sizeof(t->name));
        t->state = ti.pth_run_state;
        t->priority = ti.pth_curpri;
        t->user_ns = ti.pth_user_time;
        t->system_ns = ti.pth_system_time;
        pl_ptc c;
        memset(&c, 0, sizeof(c));
        int r = proc_pidinfo(pid, PL_PROC_PIDTHREADCOUNTS, tids[i], &c, sizeof(c));
        if (r > 8 && c.len > 0) {
            int levels = (r - 8) / (int)sizeof(pl_ptc_data);
            if (levels > c.len) levels = c.len;
            if (levels > PL_THREAD_LEVELS) levels = PL_THREAD_LEVELS;
            t->nlevels = levels;
            for (int k = 0; k < levels; k++) {
                t->level_ns[k] = (c.counts[k].user_mach + c.counts[k].system_mach) * tb.numer / tb.denom;
                t->level_cycles[k] = c.counts[k].cycles;
                t->level_instr[k] = c.counts[k].instructions;
                t->level_energy_nj[k] = c.counts[k].energy_nj;
            }
        }
    }
    free(tids);
    return out_n;
}

int pl_regions_read(int pid, pl_region *out, int max) {
    uint64_t addr = 0;
    int n = 0;
    while (n < max) {
        struct proc_regionwithpathinfo rp;
        memset(&rp, 0, sizeof(rp));
        int r = proc_pidinfo(pid, PROC_PIDREGIONPATHINFO, addr, &rp, sizeof(rp));
        if (r <= 0) {
            if (n == 0 && errno != 0 && errno != EINVAL) return -1;
            break; // EINVAL past the last region
        }
        const struct proc_regioninfo *pi = &rp.prp_prinfo;
        if (pi->pri_size == 0) break;
        pl_region *g = &out[n++];
        g->addr = pi->pri_address;
        g->size = pi->pri_size;
        g->resident = (uint64_t)pi->pri_pages_resident * vm_page_size;
        g->swapped = (uint64_t)pi->pri_pages_swapped_out * vm_page_size;
        g->tag = pi->pri_user_tag;
        g->share_mode = pi->pri_share_mode;
        g->prot = (int)pi->pri_protection;
        strlcpy(g->path, rp.prp_vip.vip_path, sizeof(g->path));
        uint64_t next = pi->pri_address + pi->pri_size;
        if (next <= addr) break; // never loop
        addr = next;
    }
    return n;
}

static void addr_text(const struct in_sockinfo *in, int remote, char *buf, size_t len, int *port) {
    const struct in4in6_addr *a4 = remote ? &in->insi_faddr.ina_46 : &in->insi_laddr.ina_46;
    const struct in6_addr *a6 = remote ? &in->insi_faddr.ina_6 : &in->insi_laddr.ina_6;
    *port = ntohs((uint16_t)(remote ? in->insi_fport : in->insi_lport));
    buf[0] = 0;
    if (in->insi_vflag & INI_IPV4) inet_ntop(AF_INET, &a4->i46a_addr4, buf, (socklen_t)len);
    else if (in->insi_vflag & INI_IPV6) inet_ntop(AF_INET6, a6, buf, (socklen_t)len);
}

int pl_files_read(int pid, pl_file *out, int max) {
    if (max <= 0) return 0;
    int cap = max;
    struct proc_fdinfo *fds = calloc((size_t)cap, sizeof(*fds));
    if (!fds) return -1;
    int bytes = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, cap * (int)sizeof(*fds));
    if (bytes <= 0) {
        int e = errno;
        free(fds);
        errno = e ? e : ESRCH;
        return -1;
    }
    int nf = bytes / (int)sizeof(*fds);
    int n = 0;
    for (int i = 0; i < nf && n < max; i++) {
        pl_file *f = &out[n];
        memset(f, 0, sizeof(*f));
        f->fd = fds[i].proc_fd;
        f->tcp_state = -1;
        f->kind = PL_FILE_OTHER;
        switch (fds[i].proc_fdtype) {
        case PROX_FDTYPE_VNODE: {
            struct vnode_fdinfowithpath v;
            if (proc_pidfdinfo(pid, f->fd, PROC_PIDFDVNODEPATHINFO, &v, sizeof(v)) != (int)sizeof(v)) break;
            strlcpy(f->path, v.pvip.vip_path, sizeof(f->path));
            mode_t mode = (mode_t)v.pvip.vip_vi.vi_stat.vst_mode;
            f->kind = S_ISDIR(mode) ? PL_FILE_DIR : (S_ISCHR(mode) || S_ISBLK(mode)) ? PL_FILE_DEVICE
                    : S_ISFIFO(mode) ? PL_FILE_PIPE : PL_FILE_REGULAR;
            break;
        }
        case PROX_FDTYPE_PIPE:
            f->kind = PL_FILE_PIPE;
            break;
        case PROX_FDTYPE_KQUEUE:
        case PROX_FDTYPE_FSEVENTS:
            f->kind = PL_FILE_EVENT;
            break;
        case PROX_FDTYPE_PSHM:
            f->kind = PL_FILE_SHM;
            break;
        case PROX_FDTYPE_SOCKET: {
            struct socket_fdinfo s;
            f->kind = PL_FILE_SOCKET;
            if (proc_pidfdinfo(pid, f->fd, PROC_PIDFDSOCKETINFO, &s, sizeof(s)) != (int)sizeof(s)) break;
            if (s.psi.soi_kind == SOCKINFO_TCP) {
                f->kind = PL_FILE_TCP;
                f->tcp_state = s.psi.soi_proto.pri_tcp.tcpsi_state;
                addr_text(&s.psi.soi_proto.pri_tcp.tcpsi_ini, 0, f->laddr, sizeof(f->laddr), &f->lport);
                addr_text(&s.psi.soi_proto.pri_tcp.tcpsi_ini, 1, f->raddr, sizeof(f->raddr), &f->rport);
            } else if (s.psi.soi_kind == SOCKINFO_IN) {
                f->kind = s.psi.soi_protocol == IPPROTO_UDP ? PL_FILE_UDP : PL_FILE_SOCKET;
                addr_text(&s.psi.soi_proto.pri_in, 0, f->laddr, sizeof(f->laddr), &f->lport);
                addr_text(&s.psi.soi_proto.pri_in, 1, f->raddr, sizeof(f->raddr), &f->rport);
            } else if (s.psi.soi_kind == SOCKINFO_UN) {
                f->kind = PL_FILE_UNIX;
                const struct sockaddr_un *sun = &s.psi.soi_proto.pri_un.unsi_addr.ua_sun;
                if (sun->sun_len > offsetof(struct sockaddr_un, sun_path))
                    strlcpy(f->path, sun->sun_path, sizeof(f->path));
            }
            break;
        }
        }
        n++;
    }
    free(fds);
    return n;
}

// -------------------------------------------------- Traffic per process ----
//
// NetworkStatistics is the private framework behind nettop(1). It keeps one
// "source" per connection and calls blocks on a queue of ours: for each new
// source, for its description (process, interface, counters), for its final
// counters, and when it is gone. Counters belong to connections, so they are
// added up per process here, or closing one would make a process's total drop.

typedef struct { // one connection
    int32_t pid; // 0 until its description arrives
    int loopback;
    uint64_t rx, tx;           // latest counters
    uint64_t rx_done, tx_done; // the part already added to its process
} net_flow;

typedef struct {
    pl_netproc p;
    int flows; // open connections
} net_total;

static struct {
    int state; // 0 not started, 1 running, -1 unavailable
    void *mgr;
    dispatch_queue_t q; // guards what follows
    net_total *totals;
    int n, cap;
    void (*set_desc)(void *, void (^)(CFDictionaryRef));
    void (*set_counts)(void *, void (^)(CFDictionaryRef));
    void (*set_removed)(void *, void (^)(void));
    void (*query_descs)(void *, void (^)(void));  // process and interface
    void (*query_counts)(void *, void (^)(void)); // bytes so far
} net;

static net_total *net_total_of(int32_t pid) {
    for (int i = 0; i < net.n; i++)
        if (net.totals[i].p.pid == pid) return &net.totals[i];
    if (net.n == net.cap) {
        int cap = net.cap ? net.cap * 2 : 128;
        net_total *t = realloc(net.totals, (size_t)cap * sizeof(*t));
        if (!t) return NULL;
        net.totals = t;
        net.cap = cap;
    }
    net_total *t = &net.totals[net.n++];
    memset(t, 0, sizeof(*t));
    t->p.pid = pid;
    return t;
}

static int net_num(CFDictionaryRef d, CFStringRef key, int64_t *out) {
    CFTypeRef v = CFDictionaryGetValue(d, key);
    if (!v) return 0;
    if (CFGetTypeID(v) == CFBooleanGetTypeID()) {
        *out = CFBooleanGetValue((CFBooleanRef)v);
        return 1;
    }
    return CFGetTypeID(v) == CFNumberGetTypeID() && CFNumberGetValue((CFNumberRef)v, kCFNumberSInt64Type, out);
}

static void net_update(net_flow *f, CFDictionaryRef d) {
    if (!d) return;
    int64_t v;
    if (net_num(d, CFSTR("rxBytes"), &v) && (uint64_t)v > f->rx) f->rx = (uint64_t)v;
    if (net_num(d, CFSTR("txBytes"), &v) && (uint64_t)v > f->tx) f->tx = (uint64_t)v;
    if (net_num(d, CFSTR("ifLoopback"), &v)) f->loopback = v != 0;
    // The effective PID is the app a system service connects on behalf of.
    if (!f->pid && ((net_num(d, CFSTR("epid"), &v) && v > 0) || (net_num(d, CFSTR("processID"), &v) && v > 0))) {
        f->pid = (int32_t)v;
        net_total *t = net_total_of(f->pid);
        if (t) t->flows++;
    }
    if (!f->pid || f->loopback) return;
    net_total *t = net_total_of(f->pid);
    if (!t) return;
    t->p.rx += f->rx - f->rx_done;
    t->p.tx += f->tx - f->tx_done;
    f->rx_done = f->rx;
    f->tx_done = f->tx;
}

static void net_start(void) {
    net.state = -1;
    void *h = dlopen("/System/Library/PrivateFrameworks/NetworkStatistics.framework/NetworkStatistics", RTLD_LAZY);
    if (!h) return;
    void *(*create)(CFAllocatorRef, dispatch_queue_t, void (^)(void *, void *)) = dlsym(h, "NStatManagerCreate");
    int (*add_tcp)(void *, int, int) = dlsym(h, "NStatManagerAddAllTCPWithFilter");
    int (*add_udp)(void *, int, int) = dlsym(h, "NStatManagerAddAllUDPWithFilter");
    net.set_desc = dlsym(h, "NStatSourceSetDescriptionBlock");
    net.set_counts = dlsym(h, "NStatSourceSetCountsBlock");
    net.set_removed = dlsym(h, "NStatSourceSetRemovedBlock");
    net.query_descs = dlsym(h, "NStatManagerQueryAllSourcesDescriptions");
    net.query_counts = dlsym(h, "NStatManagerQueryAllSources");
    if (!create || !add_tcp || !add_udp || !net.set_desc || !net.set_counts || !net.set_removed ||
        !net.query_descs || !net.query_counts) return;

    net.q = dispatch_queue_create("pulse.netstat", DISPATCH_QUEUE_SERIAL);
    net.mgr = create(kCFAllocatorDefault, net.q, ^(void *src, void *unused) {
        (void)unused;
        net_flow *f = src ? calloc(1, sizeof(*f)) : NULL;
        if (!f) return;
        net.set_desc(src, ^(CFDictionaryRef d) { net_update(f, d); });
        net.set_counts(src, ^(CFDictionaryRef d) { net_update(f, d); });
        net.set_removed(src, ^{
            net_total *t = f->pid ? net_total_of(f->pid) : NULL;
            if (t) t->flows--;
            free(f);
        });
    });
    if (!net.mgr) return;
    add_tcp(net.mgr, 0, 0);
    add_udp(net.mgr, 0, 0);
    net.state = 1;
}

// net_wait runs a query and waits up to `patience` ns for its answers.
static void net_wait(void (*query)(void *, void (^)(void)), int64_t patience) {
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    dispatch_retain(done); // the block's reference: it may run after a timeout
    query(net.mgr, ^{
        dispatch_semaphore_signal(done);
        dispatch_release(done);
    });
    dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, patience));
    dispatch_release(done);
}

int pl_netprocs_read(pl_netproc *out, int max) {
    // The first answer is the baseline every later one is compared with, so
    // it is worth waiting for.
    int64_t patience = 250 * NSEC_PER_MSEC;
    if (net.state == 0) {
        net_start();
        patience = 2 * NSEC_PER_SEC;
    }
    if (net.state < 0) return -1;

    // Descriptions name the process but carry stale counters for connections
    // still open, so both are needed. Normally a few milliseconds each; if
    // not, the last known totals will do.
    net_wait(net.query_descs, patience);
    net_wait(net.query_counts, patience);

    __block int n = 0;
    dispatch_sync(net.q, ^{
        int kept = 0;
        for (int i = 0; i < net.n; i++) {
            net_total t = net.totals[i];
            if (n < max) out[n++] = t.p;
            // Forget processes that are gone.
            if (t.flows > 0 || kill(t.p.pid, 0) == 0 || errno != ESRCH) net.totals[kept++] = t;
        }
        net.n = kept;
    });
    return n;
}
