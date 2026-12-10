//go:build darwin

// probe.c — see probe.h for an overview.

#include "probe.h"

#include <errno.h>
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

int pl_cpu_cluster_types(char *out, int max) {
    io_registry_entry_t cpus =
        IORegistryEntryFromPath(kIOMainPortDefault, "IODeviceTree:/cpus");
    if (cpus == MACH_PORT_NULL) return -1;

    io_iterator_t it = MACH_PORT_NULL;
    if (IORegistryEntryGetChildIterator(cpus, kIODeviceTreePlane, &it) != KERN_SUCCESS) {
        IOObjectRelease(cpus);
        return -1;
    }

    memset(out, 0, (size_t)max);
    int found = 0;
    io_object_t child;
    while ((child = IOIteratorNext(it)) != MACH_PORT_NULL) {
        CFTypeRef id_ref = IORegistryEntryCreateCFProperty(
            child, CFSTR("logical-cpu-id"), kCFAllocatorDefault, 0);
        CFTypeRef ct_ref = IORegistryEntryCreateCFProperty(
            child, CFSTR("cluster-type"), kCFAllocatorDefault, 0);

        int id = -1;
        cf_to_int(id_ref, &id);
        char type = '?';
        if (ct_ref && CFGetTypeID(ct_ref) == CFDataGetTypeID() &&
            CFDataGetLength((CFDataRef)ct_ref) > 0) {
            type = (char)CFDataGetBytePtr((CFDataRef)ct_ref)[0];
        }
        if (id >= 0 && id < max) {
            out[id] = type;
            if (id + 1 > found) found = id + 1;
        }
        if (id_ref) CFRelease(id_ref);
        if (ct_ref) CFRelease(ct_ref);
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
