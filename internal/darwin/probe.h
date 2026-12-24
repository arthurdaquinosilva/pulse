// probe.h — thin C layer over the Mach / BSD / IOKit interfaces that macOS
// exposes for system telemetry. Every function here is a direct, allocation-
// free (from Go's point of view) read of kernel state; all derived values
// (rates, percentages) are computed on the Go side.
//
// Kernel interfaces used:
//   host_processor_info()  per-CPU scheduler tick counters      (Mach)
//   host_statistics64()    virtual-memory page accounting        (Mach)
//   mach_timebase_info()   Mach absolute-time → nanoseconds      (Mach)
//   proc_listallpids()     enumerate processes                   (libproc)
//   proc_pidinfo()         per-process BSD + Mach task info      (libproc)
//   proc_pid_rusage()      per-process resource usage (v6)       (libproc)
//   sysctl(NET_RT_IFLIST2) 64-bit network interface counters     (BSD)
//   IOBlockStorageDriver   block-device I/O statistics           (IOKit)
//   IODeviceTree:/cpus     CPU cluster topology                  (IOKit)
//   IOReport "Energy Model" hardware energy counters               (IOReport)
//   AppleSMC key PSTR      whole-system power                    (SMC)
//   NetworkStatistics      traffic per process                   (private framework)
//   IOAccelerator          GPU utilisation and memory            (IOKit)

#ifndef PULSE_PROBE_H
#define PULSE_PROBE_H

#include <stdint.h>

// ---------------------------------------------------------------- CPU ----

typedef struct {
    uint64_t user;
    uint64_t system;
    uint64_t idle;
    uint64_t nice;
} pl_cpu_ticks;

// Fills up to `max` entries, writes the CPU count to *n. Returns 0 on success.
int pl_cpu_ticks_read(pl_cpu_ticks *out, int max, int *n);

// Writes the cluster-type letter ('E', 'P', 'M', ...) of logical CPU i into
// types[i] and the number of the physical cluster it sits in into ids[i] (-1
// if unknown), as published by the device tree. Returns the number of CPUs found,
// or -1 when the device tree is unavailable (e.g. Intel Macs).
int pl_cpu_clusters(char *types, int *ids, int max);

// ------------------------------------------------------------- Memory ----

typedef struct {
    uint64_t page_size;
    uint64_t total_bytes;

    // Page counts (multiply by page_size for bytes).
    uint64_t free_count;
    uint64_t active_count;
    uint64_t inactive_count;
    uint64_t speculative_count;
    uint64_t wire_count;
    uint64_t compressor_count;   // pages *occupied by* the compressor
    uint64_t purgeable_count;
    uint64_t external_count;     // file-backed pages
    uint64_t internal_count;     // anonymous pages
    uint64_t throttled_count;
    uint64_t compressed_count;   // pages *stored in* the compressor (uncompressed size)

    // Cumulative event counters since boot.
    uint64_t faults;
    uint64_t cow_faults;
    uint64_t pageins;
    uint64_t pageouts;
    uint64_t swapins;
    uint64_t swapouts;
    uint64_t compressions;
    uint64_t decompressions;

    uint64_t swap_total;
    uint64_t swap_used;

    int32_t  pressure_available; // kern.memorystatus_level (% of memory available)
    int32_t  pressure_state;     // kern.memorystatus_vm_pressure_level: 1 normal, 2 warn, 4 critical
} pl_vm;

int pl_vm_read(pl_vm *out);

// ---------------------------------------------------------------- Misc ---

// Load averages over 1, 5, 15 minutes. Returns 0 on success.
int pl_loadavg(double out[3]);

// ----------------------------------------------------------- Processes ---

enum {
    PL_PROC_HAS_BSD    = 1 << 0,
    PL_PROC_HAS_TASK   = 1 << 1, // Mach task info readable (same user or root)
    PL_PROC_HAS_RUSAGE = 1 << 2,
};

typedef struct {
    int32_t  pid;
    int32_t  ppid;
    uint32_t uid;
    uint32_t status;          // SIDL=1 SRUN=2 SSLEEP=3 SSTOP=4 SZOMB=5
    int32_t  nice;
    int32_t  priority;
    uint32_t flags;           // PL_PROC_* bits
    uint32_t threads;
    uint32_t running_threads;
    char     name[64];

    uint64_t start_sec;
    uint64_t start_usec;

    uint64_t user_ns;         // cumulative CPU time in user mode
    uint64_t system_ns;       // cumulative CPU time in kernel mode
    uint64_t rss;             // resident set size, bytes
    uint64_t vsize;           // virtual address space size, bytes
    uint64_t footprint;       // physical footprint, bytes (what Activity Monitor shows)

    uint64_t faults;
    uint64_t pageins;
    uint64_t csw;             // context switches
    uint64_t syscalls_mach;
    uint64_t syscalls_unix;

    uint64_t disk_read;       // bytes read from storage
    uint64_t disk_written;    // bytes written to storage
    uint64_t instructions;    // retired instructions (PMC)
    uint64_t cycles;          // CPU cycles (PMC)
    uint64_t energy_nj;       // energy billed to the process, nanojoules
} pl_proc;

// Fills up to `max` processes. Returns the number written, or -1 on error.
// If the return value equals `max`, the buffer may have been too small.
int pl_procs_read(pl_proc *out, int max);

// Absolute executable path for pid into buf. Returns length, or <= 0 on error.
int pl_proc_path(int pid, char *buf, int buflen);

// ------------------------------------------------------------- Network ---

typedef struct {
    char     name[16];
    uint32_t flags;           // IFF_* flags
    uint64_t ibytes;
    uint64_t obytes;
    uint64_t ipackets;
    uint64_t opackets;
    uint64_t ierrors;
    uint64_t oerrors;
} pl_netif;

// Returns number of interfaces written, or -1 on error.
int pl_net_read(pl_netif *out, int max);

// ---------------------------------------------------------------- Disk ---

typedef struct {
    uint64_t bytes_read;
    uint64_t bytes_written;
    uint64_t reads;
    uint64_t writes;
    uint64_t read_time_ns;
    uint64_t write_time_ns;
} pl_disk;

// Sums statistics across all block storage drivers. Returns 0 on success.
int pl_disk_read(pl_disk *out);

// --------------------------------------------------------------- Power ---

enum {
    PL_PW_CPU    = 1 << 0,
    PL_PW_GPU    = 1 << 1,
    PL_PW_ANE    = 1 << 2,
    PL_PW_DRAM   = 1 << 3,
    PL_PW_SYSTEM = 1 << 4,
};

typedef struct {
    // Cumulative energy since the first call, nanojoules. IOReport hands
    // out per-interval deltas; probe.c sums them so Go sees counters.
    uint64_t cpu_nj;
    uint64_t gpu_nj;
    uint64_t ane_nj;
    uint64_t dram_nj;
    double   system_w;  // whole machine, as measured by the SMC (a gauge)
    uint32_t has;       // PL_PW_* bits for the fields that are valid
} pl_power;

// Returns 0 when at least one domain is available, -1 otherwise. The first
// call subscribes to IOReport and opens the SMC; both stay open.
int pl_power_read(pl_power *out);

// ----------------------------------------------------------------- GPU ---

typedef struct {
    char     name[64];
    int32_t  util;      // "Device Utilization %", 0–100
    uint64_t mem_used;  // "In use system memory", bytes
} pl_gpu;

// Returns 0 on success, -1 when no GPU statistics are published.
int pl_gpu_read(pl_gpu *out);

// ---------------------------------------------------------------- clocks
// Per-core time in each performance state, from IOReport's "CPU Stats" /
// "CPU Core Performance States" channels, accumulated since the first call.

#define PL_CLK_MAX_STEPS 40

typedef struct {
    char     kind;                       // the core's cluster letter: 'E', 'P', 'M', ...
    int32_t  nsteps;
    uint64_t ticks[PL_CLK_MAX_STEPS];    // cumulative ticks at each step, slowest first
} pl_clock_core;

// Fills out with up to max cores in IOReport's order (logical CPU order).
// Returns the number of cores, or -1 when IOReport has no such channels.
int pl_clocks_read(pl_clock_core *out, int max);

// A frequency table from the power manager's voltage-states*-sram
// properties, as published (units differ between chips: Hz or kHz).
typedef struct {
    int32_t  id;                         // N in "voltage-statesN-sram"
    int32_t  n;
    uint32_t freq[PL_CLK_MAX_STEPS];
} pl_freq_table;

int pl_freq_tables(pl_freq_table *out, int max);

// --------------------------------------------------------------- thermal
// Temperatures and fans from the SMC, and the system's thermal pressure.

typedef struct {
    char   key[5];
    double celsius;
} pl_sensor;

typedef struct {
    double rpm, min_rpm, max_rpm;
} pl_fan;

// Reads the SMC temperature keys whose names start with one of prefixes
// (a string of two-letter prefixes, e.g. "TpTeTg"; fixed by the first
// call). The first call finds and reads them all; later calls refresh a
// few in turn and return the rest as last read. Returns the number of
// sensors, or -1 without access to the SMC.
int pl_sensors_read(const char *prefixes, pl_sensor *out, int max);
int pl_fans_read(pl_fan *out, int max);

// The OSThermalPressureLevel published as com.apple.system.thermalpressurelevel:
// 0 nominal, 1 moderate, 2 heavy, 3 trapping, 4 sleeping; -1 if unavailable.
int pl_thermal_pressure(void);

// ------------------------------------------------------------- inspect
// The inside of one process: threads, memory regions and open files. These
// work without root for the user's own processes. Each returns the number
// of items written, or -1 with errno set when the process cannot be read
// (EPERM: another user's; ESRCH: gone).

#define PL_THREAD_LEVELS 4

typedef struct {
    uint64_t tid;
    char     name[64];
    int      state;    // TH_STATE_*: 1 running, 2 stopped, 3 waiting, 4 uninterruptible, 5 halted
    int      priority;
    uint64_t user_ns, system_ns;
    // Per core type (perf level 0 = fastest): time, cycles, instructions,
    // energy. nlevels is 0 when the kernel does not provide them.
    int      nlevels;
    uint64_t level_ns[PL_THREAD_LEVELS];
    uint64_t level_cycles[PL_THREAD_LEVELS];
    uint64_t level_instr[PL_THREAD_LEVELS];
    uint64_t level_energy_nj[PL_THREAD_LEVELS];
} pl_thread;

int pl_threads_read(int pid, pl_thread *out, int max);

typedef struct {
    uint64_t addr, size;
    uint64_t resident, swapped; // bytes
    uint32_t tag;               // VM_MEMORY_* user tag
    int      share_mode;        // SM_*
    int      prot;              // VM_PROT_* bits
    char     path[512];
} pl_region;

int pl_regions_read(int pid, pl_region *out, int max);

enum { PL_FILE_OTHER, PL_FILE_REGULAR, PL_FILE_DIR, PL_FILE_DEVICE, PL_FILE_PIPE,
       PL_FILE_TCP, PL_FILE_UDP, PL_FILE_UNIX, PL_FILE_SOCKET, PL_FILE_EVENT, PL_FILE_SHM };

typedef struct {
    int  fd;
    int  kind;       // PL_FILE_*
    int  tcp_state;  // TSI_S_*, -1 when not TCP
    int  lport, rport;
    char path[512];  // files, directories, devices; unix socket path
    char laddr[64], raddr[64];
} pl_file;

int pl_files_read(int pid, pl_file *out, int max);

// -------------------------------------------------- Traffic per process ----

typedef struct {
    int32_t pid;
    uint64_t rx, tx; // bytes, cumulative while pulse runs; loopback excluded
} pl_netproc;

// Reads the traffic of every process that has used the network, up to `max`
// entries. The first call subscribes to the kernel's per-connection
// statistics, as nettop(1) does; no root needed. Connections that open and
// close between two calls are counted too. Returns the number of processes,
// or -1 when the statistics are unavailable.
int pl_netprocs_read(pl_netproc *out, int max);

#endif
