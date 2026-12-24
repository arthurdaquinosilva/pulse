// probe_check.c — a stress harness for probe.c, built outside of Go so the
// C code can run under clang's AddressSanitizer and UndefinedBehavior-
// Sanitizer, which cgo cannot enable on macOS. `make probe-check` builds and
// runs it.
//
// It calls every probe function many times and checks three things:
//   1. no memory errors (ASan: overflows, use-after-free, double free) and
//      no undefined behaviour (UBSan: misaligned access, overflow, ...);
//   2. no leaked Mach port rights. Every Mach and IOKit object handle is a
//      port right in the task's port namespace; forgetting one
//      IOObjectRelease or vm_deallocate grows that namespace forever. The
//      harness counts the task's port names before and after;
//   3. no leaked heap memory, by running under leaks(1) (see the Makefile).
//
// It also sanity-checks the values, so a probe that silently returns zeros
// fails too.

#include "../probe.h"

#include <mach/mach.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static int failures = 0;

#define CHECK(cond, ...)                                  \
    do {                                                  \
        if (!(cond)) {                                    \
            fprintf(stderr, "FAIL %s:%d: ", __FILE__, __LINE__); \
            fprintf(stderr, __VA_ARGS__);                 \
            fputc('\n', stderr);                          \
            failures++;                                   \
        }                                                 \
    } while (0)

static unsigned port_names(void) {
    mach_port_name_array_t names = NULL;
    mach_port_type_array_t types = NULL;
    mach_msg_type_number_t n = 0, nt = 0;
    if (mach_port_names(mach_task_self(), &names, &n, &types, &nt) != KERN_SUCCESS) return 0;
    vm_deallocate(mach_task_self(), (vm_address_t)names, n * sizeof(*names));
    vm_deallocate(mach_task_self(), (vm_address_t)types, nt * sizeof(*types));
    return n;
}

static void round_trip(int verbose) {
    pl_cpu_ticks ticks[512];
    int ncpu = 0;
    CHECK(pl_cpu_ticks_read(ticks, 512, &ncpu) == 0, "pl_cpu_ticks_read failed");
    CHECK(ncpu > 0 && ncpu <= 512, "ncpu = %d", ncpu);
    uint64_t total = 0;
    for (int i = 0; i < ncpu; i++) total += ticks[i].user + ticks[i].system + ticks[i].idle + ticks[i].nice;
    CHECK(total > 0, "all CPU ticks are zero");

    // A buffer smaller than the CPU count must be respected.
    pl_cpu_ticks one[1];
    int n1 = 0;
    CHECK(pl_cpu_ticks_read(one, 1, &n1) == 0 && n1 == 1, "short buffer: n = %d", n1);

    char types[512];
    int cluster_ids[512];
    int nt = pl_cpu_clusters(types, cluster_ids, (int)sizeof(types));
    CHECK(nt == -1 || nt == ncpu, "cluster types for %d CPUs, expected %d", nt, ncpu);

    pl_vm vm;
    CHECK(pl_vm_read(&vm) == 0, "pl_vm_read failed");
    CHECK(vm.page_size >= 4096 && vm.total_bytes > 0, "page %llu total %llu",
          (unsigned long long)vm.page_size, (unsigned long long)vm.total_bytes);
    CHECK(vm.wire_count > 0, "no wired pages");

    double load[3];
    CHECK(pl_loadavg(load) == 0 && load[0] >= 0, "pl_loadavg failed");

    static pl_proc procs[8192];
    int np = pl_procs_read(procs, 8192);
    CHECK(np > 10, "only %d processes", np);
    int self = 0;
    for (int i = 0; i < np; i++) {
        CHECK(procs[i].name[sizeof(procs[i].name) - 1] == 0, "name of PID %d not terminated", procs[i].pid);
        if (procs[i].pid == getpid()) {
            self = 1;
            CHECK(procs[i].flags & PL_PROC_HAS_TASK, "no task info for ourselves");
            CHECK(procs[i].rss > 0 && procs[i].threads > 0, "own rss %llu threads %u",
                  (unsigned long long)procs[i].rss, procs[i].threads);
        }
    }
    CHECK(self, "own process not listed");

    // A tiny buffer must not be overrun.
    pl_proc few[3];
    CHECK(pl_procs_read(few, 3) == 3, "short process buffer");

    char path[4096];
    int pl = pl_proc_path(getpid(), path, (int)sizeof(path));
    CHECK(pl > 0 && path[0] == '/', "own path: %d", pl);
    CHECK(pl_proc_path(-1, path, (int)sizeof(path)) <= 0, "path for PID -1");

    pl_netif ifs[256];
    int ni = pl_net_read(ifs, 256);
    CHECK(ni > 0, "no network interfaces");
    for (int i = 0; i < ni; i++) CHECK(ifs[i].name[sizeof(ifs[i].name) - 1] == 0, "interface name not terminated");
    pl_netif oneif[1];
    CHECK(pl_net_read(oneif, 1) == 1, "short interface buffer");

    static pl_netproc nps[4096];
    int nnp = pl_netprocs_read(nps, 4096);
    CHECK(nnp >= -1 && nnp <= 4096, "pl_netprocs_read returned %d", nnp);
    for (int i = 0; i < nnp; i++) CHECK(nps[i].pid > 0, "traffic of PID %d", nps[i].pid);
    pl_netproc onenp[1];
    CHECK(pl_netprocs_read(onenp, 1) <= 1, "short traffic buffer");

    pl_disk d;
    CHECK(pl_disk_read(&d) == 0, "pl_disk_read failed");

    pl_power pw;
    int pr = pl_power_read(&pw);
    CHECK(pr == 0 || pr == -1, "pl_power_read returned %d", pr);

    pl_gpu g;
    int gr = pl_gpu_read(&g);
    CHECK(gr == 0 || gr == -1, "pl_gpu_read returned %d", gr);
    if (gr == 0) CHECK(g.util >= 0 && g.util <= 100, "GPU utilisation %d%%", g.util);

    // Clocks: residency per core, a frequency table per cluster type.
    static pl_clock_core cores[256];
    int nc = pl_clocks_read(cores, 256);
    CHECK(nc == -1 || (nc > 0 && nc <= 256), "pl_clocks_read returned %d", nc);
    for (int i = 0; i < nc; i++)
        CHECK(cores[i].nsteps >= 0 && cores[i].nsteps <= PL_CLK_MAX_STEPS, "core %d: %d steps", i, cores[i].nsteps);
    pl_clock_core onecore[1];
    CHECK(nc == -1 || pl_clocks_read(onecore, 1) == 1, "short clock buffer");
    pl_freq_table tables[64];
    int ntab = pl_freq_tables(tables, 64);
    CHECK(ntab >= -1 && ntab <= 64, "pl_freq_tables returned %d", ntab);
    for (int i = 0; i < ntab; i++) CHECK(tables[i].n > 0 && tables[i].n <= PL_CLK_MAX_STEPS, "table %d: %d entries", i, tables[i].n);

    // Heat: sensors (a small buffer must be respected), fans, pressure.
    pl_sensor sensors[512];
    int ns = pl_sensors_read("TpTeTCTcTgTGTHTB", sensors, 512);
    CHECK(ns >= -1 && ns <= 512, "pl_sensors_read returned %d", ns);
    for (int i = 0; i < ns; i++) {
        CHECK(sensors[i].key[4] == 0, "sensor key not terminated");
        CHECK(sensors[i].celsius > 0 && sensors[i].celsius < 150, "sensor %s at %.1f", sensors[i].key, sensors[i].celsius);
    }
    pl_sensor twosensors[2];
    int ns2 = pl_sensors_read("TpTeTCTcTgTGTHTB", twosensors, 2);
    CHECK(ns2 <= 2, "short sensor buffer: %d", ns2);
    pl_fan fans[10];
    int nf = pl_fans_read(fans, 10);
    CHECK(nf >= -1 && nf <= 10, "pl_fans_read returned %d", nf);
    for (int i = 0; i < nf; i++) CHECK(fans[i].rpm >= 0, "fan %d at %.0f rpm", i, fans[i].rpm);
    int tp = pl_thermal_pressure();
    CHECK(tp >= -1 && tp <= 4, "thermal pressure %d", tp);

    // Inspect: our own process, and PID 1, which belongs to root.
    static pl_thread threads[256];
    int nth = pl_threads_read(getpid(), threads, 256);
    CHECK(nth > 0, "no threads for ourselves");
    for (int i = 0; i < nth; i++) {
        CHECK(threads[i].name[sizeof(threads[i].name) - 1] == 0, "thread name not terminated");
        CHECK(threads[i].nlevels >= 0 && threads[i].nlevels <= PL_THREAD_LEVELS, "thread levels %d", threads[i].nlevels);
    }
    pl_thread onethread[1];
    CHECK(pl_threads_read(getpid(), onethread, 1) == 1, "short thread buffer");
    static pl_region regs[4096];
    int nreg = pl_regions_read(getpid(), regs, 4096);
    CHECK(nreg > 10, "only %d regions for ourselves", nreg);
    for (int i = 0; i < nreg; i++) CHECK(regs[i].path[sizeof(regs[i].path) - 1] == 0, "region path not terminated");
    pl_region tworegs[2];
    CHECK(pl_regions_read(getpid(), tworegs, 2) == 2, "short region buffer");
    static pl_file files[512];
    int nfiles = pl_files_read(getpid(), files, 512);
    CHECK(nfiles >= 3, "only %d files for ourselves", nfiles);
    pl_file onefile[1];
    CHECK(pl_files_read(getpid(), onefile, 1) == 1, "short file buffer");
    if (getuid() != 0) {
        CHECK(pl_threads_read(1, threads, 256) == -1, "read launchd's threads without root");
        CHECK(pl_files_read(1, files, 512) == -1, "read launchd's files without root");
    }

    if (verbose) {
        printf("inspect: %d threads (%d core types), %d regions, %d files\n", nth, nth > 0 ? threads[0].nlevels : 0, nreg, nfiles);
        printf("clocks: %d cores, %d frequency tables; heat: %d sensors, %d fans, pressure %d\n", nc, ntab, ns, nf, tp);
        printf("probe: %d CPUs, %d cluster types, %d processes, %d interfaces, page %llu B\n",
               ncpu, nt, np, ni, (unsigned long long)vm.page_size);
        printf("traffic: %d processes\n", nnp);
        if (pr == 0)
            printf("power: cpu %llu, gpu %llu, ane %llu, dram %llu nJ (cumulative)\n",
                   (unsigned long long)pw.cpu_nj, (unsigned long long)pw.gpu_nj,
                   (unsigned long long)pw.ane_nj, (unsigned long long)pw.dram_nj);
        if (gr == 0) printf("gpu: %s, %d%% busy, %llu MiB in use\n", g.name, g.util,
                            (unsigned long long)(g.mem_used >> 20));
    }
}

int main(int argc, char **argv) {
    int rounds = argc > 1 ? atoi(argv[1]) : 300;

    round_trip(1); // warm-up: lazily created ports (IOKit main port, ...) appear here
    unsigned before = port_names();
    for (int i = 0; i < rounds; i++) round_trip(0);
    unsigned after = port_names();

    printf("port names: %u before, %u after %d rounds\n", before, after, rounds);
    CHECK(after <= before + 2, "Mach port names grew from %u to %u: a port right is leaking", before, after);

    if (failures) {
        fprintf(stderr, "%d check(s) failed\n", failures);
        return 1;
    }
    printf("ok\n");
    return 0;
}
