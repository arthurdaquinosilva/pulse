package ui

import (
	"strings"

	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/learn"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// topic explains one metric. Where Linux and macOS differ, the linux*
// fields override the defaults; os restricts a topic to one platform.
type topic struct {
	title       string
	os          string // "", "darwin" or "linux"
	source      string
	linuxSource string
	body        []string
	linuxBody   []string
}

var topics = []topic{
	{
		title:  "How any monitor measures anything: counters and deltas",
		source: "every metric in pulse",
		body: []string{
			"The kernel almost never reports a rate. It keeps cumulative counters that only grow: ticks spent idle since boot, bytes received since boot, page faults since boot. A monitor reads every counter, waits, reads again, and divides the difference by the elapsed wall-clock time.",
			"That's why the first frame takes a moment: with a single reading there is nothing to compare against. It's also why a shorter refresh interval looks noisier. Fewer events fall inside each window, so the ratio jumps around more.",
		},
	},
	{
		title:  "What's happening: how pulse reads the signs",
		source: "pulse's own rules (internal/insight)",
		body: []string{
			"The card at the top of the Overview turns the numbers into sentences, using the checks a careful person would make: memory pressure and swapping, a busy CPU and who is using it, work stuck on the efficiency cores, clocks held down, heat and thermal pressure, nearly full disks, container limits and GPU load. Each sentence names the measurement it rests on. Press e to open the topic that explains it, and esc to come back.",
			"A condition must hold in two of the last three samples before the card mentions it, so a one-second spike does not flash a warning, and one quiet sample does not make it vanish. Alerts (critical memory pressure, heavy thermal pressure, a disk 97% full) show at once. When nothing needs attention, the card says so and sums the machine up in one line.",
		},
	},
	{
		title:       "CPU utilisation: user, system, nice, idle",
		source:      "host_processor_info(PROCESSOR_CPU_LOAD_INFO)",
		linuxSource: "/proc/stat (the cpuN lines)",
		body: []string{
			"A timer interrupt fires on each core many times a second. On every tick the kernel charges that tick to whatever the core was doing: running user code (user), running kernel code on someone's behalf (system: syscalls, page faults, interrupts, drivers), running low-priority niced user code (nice), or nothing at all (idle).",
			"Utilisation is Δbusy ÷ Δtotal between two readings. pulse shows user time (green) and system time (red) separately, in the CPU card and in each process's details. A high system share means the workload spends its time crossing into the kernel: heavy I/O, many small syscalls, or memory pressure triggering page faults.",
		},
		linuxBody: []string{
			"Linux charges every tick of every core to one of ten states: user, nice, system, idle, iowait, irq, softirq, steal, guest and guest_nice. pulse folds them into the four bar colours. Interrupt and soft-interrupt time count as system, because the core was busy, just not with your code. Steal also counts as system: it's time the hypervisor gave your virtual CPU to another VM.",
			"iowait counts as idle. It means the core had nothing to run while some task waited for disk I/O. The core was free, so iowait is not a measure of disk saturation (despite folklore). Green is user time and red is kernel time. A lot of red means the workload keeps crossing into the kernel.",
		},
	},
	{
		title:       "Heterogeneous cores and clusters",
		source:      "sysctl hw.perflevelN.* + IORegistry IODeviceTree:/cpus (cluster-type)",
		linuxSource: "/sys/devices/cpu_core|cpu_atom/cpus · /sys/devices/system/cpu/cpuN/cpu_capacity",
		body: []string{
			"Apple Silicon mixes core designs on one chip. Efficiency cores are narrow, in-order-ish and frugal. Performance cores are wide, deeply out-of-order and power-hungry. Cores of the same kind are grouped into a cluster that shares an L2 cache and a clock/voltage domain.",
			"The scheduler places threads by Quality of Service: background work (Spotlight indexing, backups) is steered to efficiency cores, and interactive work to performance cores. So you'll often see the E cluster busy while P cores sleep, and that's by design. The System tab shows each cluster's cache sizes.",
		},
		linuxBody: []string{
			"Many modern chips mix core designs. Intel hybrid CPUs (12th gen and later) pair wide Performance cores with small Efficiency cores, and Linux exposes them as two separate PMUs, cpu_core and cpu_atom. ARM big.LITTLE and DynamIQ systems (phones, Raspberry Pi-class boards, Ampere/Graviton are homogeneous though) publish a relative cpu_capacity for each core, which pulse uses to group them into tiers.",
			"The scheduler's Energy Aware Scheduling (ARM) and Intel Thread Director hints try to put light work on small cores and heavy work on big ones. If every core reports the same capacity, pulse shows a single CPU group.",
		},
	},
	{
		title:       "Registers and caches",
		source:      "sysctl hw.perflevelN.{l1icachesize,l1dcachesize,l2cachesize,cpusperl2,sharesl2} · IODeviceTree:/cpus (logical-cluster-id) · registers from the instruction set",
		linuxSource: "/sys/devices/system/cpu/cpuN/cache/index*/{size,shared_cpu_list} · registers from the instruction set and /proc/cpuinfo flags",
		body: []string{
			"Registers are the only storage an instruction can compute on directly. 64-bit ARM names 31 general-purpose registers of 64 bits and 32 NEON vector registers of 128 bits: 760 bytes. x86-64 names 16 general-purpose registers, plus 16 vector registers of 128 bits (SSE) or 256 (AVX), or 32 of 512 (AVX-512). Every hardware thread has its own set, so pulse multiplies one set by the number of logical CPUs.",
			"These are the architectural registers, the ones a program can name. An out-of-order core has several times more physical registers and renames onto them, so that instructions reusing a name need not wait for each other. No operating system reports how many, so pulse does not show a number for them. Special-purpose registers (stack pointer, flags, matrix extensions) are left out too.",
			"Each physical core has its own L1, split into instructions (L1i) and data (L1d); an L2 is private to a core or shared by a cluster (on some Apple chips by cores of two types), and an L3, where there is one, is shared more widely. The totals add up every cache on the machine, but one thread never sees that much: it can use its own core's L1 and the L2 its core is attached to. A working set that fits in those runs many times faster than one that spills to DRAM. Press v on the Memory or System tab to see what each CPU has and which CPUs it shares with.",
			"pulse shows sizes, not how full each cache is, because the system does not report that. It would say little anyway: a cache keeps old data until something newer needs the space, so it is normally close to full even when the machine is quiet. Registers have no used or free state at all; each always holds some value.",
		},
	},
	{
		title:       "Clock speed: DVFS and performance states",
		source:      "IOReport \"CPU Core Performance States\" · IORegistry pmgr voltage-states*-sram",
		linuxSource: "/sys/devices/system/cpu/cpuN/cpufreq/stats/time_in_state · scaling_cur_freq",
		body: []string{
			"A core's clock is not fixed. The power manager moves each cluster up and down a ladder of performance states, each a pair of frequency and voltage, many times a second: dynamic voltage and frequency scaling, or DVFS. Faster steps need higher voltage, and power grows with frequency times voltage squared, so the top steps cost far more energy per instruction than the middle ones. That is why a chip sprints only when there is work waiting.",
			"The hardware counts how long each core spends at every step. pulse reads those counters twice and averages the speed over the time the core was actually running, so an idle core reads 0 rather than dragging the average down. The Clocks card's bar shows the share of running time spent at each step, slowest on the left: crowded at the right, the cluster is sprinting; at the left, it is cruising through light work or being held back by heat or Low Power Mode.",
			"On Apple Silicon each cluster has its own ladder, and the efficiency cores' tops out far lower than the performance cores'. pulse reads the ladders from the power manager's tables in the I/O Registry and the time at each step from IOReport, the private framework behind powermetrics; neither needs root.",
		},
		linuxBody: []string{
			"A core's clock is not fixed. The cpufreq governor moves each CPU up and down a ladder of frequencies, each with a matching voltage, many times a second: dynamic voltage and frequency scaling, or DVFS. Faster steps need higher voltage, and power grows with frequency times voltage squared, so the top steps cost far more energy per instruction than the middle ones.",
			"When the kernel is built with CONFIG_CPU_FREQ_STAT, each CPU's stats/time_in_state counts the time spent at every step, and pulse averages the speed over the interval and shows the share of time at each step, slowest on the left. Without it, pulse shows the current speed from scaling_cur_freq, a single moment rather than an average. time_in_state also counts idle time, at whichever step the CPU last ran.",
			"Virtual machines rarely expose cpufreq at all (the host owns the real clocks), so pulse hides clock speeds there.",
		},
	},
	{
		title:       "Logical vs physical cores (SMT / Hyper-Threading)",
		source:      "sysctl hw.logicalcpu, hw.physicalcpu",
		linuxSource: "/sys/devices/system/cpu/cpuN/topology/{core_id,physical_package_id}",
		body: []string{
			"Simultaneous multithreading lets one physical core run two hardware threads. It duplicates the architectural state (registers, program counter) but shares the execution units and caches. When one thread stalls on a cache miss, the other can use the idle execution units. Two logical CPUs on one core do not give twice the throughput: typically 15–30% more. Apple Silicon has no SMT, so logical and physical counts match. Most x86 server and desktop chips have 2-way SMT.",
		},
	},
	{
		title:       "Load average is not CPU percentage",
		source:      "getloadavg(3)",
		linuxSource: "/proc/loadavg",
		body: []string{
			"Load average is an exponentially-damped moving average of the number of threads that are runnable (running or waiting for a core) over 1, 5 and 15 minutes. It measures demand, while CPU% measures how busy the cores were.",
			"Compare it with your core count: a load of 12 on a 12-core machine means, on average, every core had one thread ready to run. Above that, threads are queueing. pulse turns the number yellow at 70% of the core count and red at 100%.",
		},
		linuxBody: []string{
			"Load average is an exponentially-damped moving average over 1, 5 and 15 minutes of the number of tasks that are runnable or in uninterruptible sleep (state D, usually waiting on disk or NFS). It measures demand, while CPU% measures how busy the cores were.",
			"Because Linux counts D-state tasks, the load can be high while the CPUs are idle: a hung NFS mount or a saturated disk raises it without using any CPU. Compare it with your core count. pulse turns it yellow at 70% of the core count and red at 100%.",
		},
	},
	{
		title:       "Per-process CPU% and CPU time",
		source:      "proc_pidinfo(PROC_PIDTASKALLINFO) → pti_total_user / pti_total_system, mach_timebase_info()",
		linuxSource: "/proc/[pid]/stat → utime, stime (fields 14–15)",
		body: []string{
			"Each process's threads accumulate user and kernel run time. pulse diffs it between samples: 100% means one core's worth of time, so a multithreaded process can show 400% on a 12-core machine.",
			"A low-level detail: these times are in Mach absolute time units, not nanoseconds. On Intel Macs one unit happens to equal 1 ns. On Apple Silicon it's a 24 MHz tick, so it has to be multiplied by 125/3 (the ratio reported by mach_timebase_info). Forgetting this is a classic bug that under-reports CPU by ~40×.",
		},
		linuxBody: []string{
			"Each process's threads accumulate user and kernel run time. pulse diffs it between samples: 100% means one core's worth of time, so a multithreaded process can exceed 100%.",
			"A low-level detail: Linux reports these times in clock ticks of USER_HZ, which is 1/100 s on every mainstream architecture. With a 1-second refresh, CPU% therefore moves in steps of about 1%. A process using 0.4% will flicker between 0% and 1%. Longer intervals smooth this out.",
		},
	},
	{
		title:  "Virtual memory and pages",
		source: "sysctl hw.pagesize · /sys/devices/system/cpu/cpu0/cache/index0/coherency_line_size",
		body: []string{
			"Every process sees its own private virtual address space. The MMU translates virtual addresses to physical ones through page tables, at page granularity, and caches recent translations in the TLB. x86 and most ARM Linux systems use 4 KiB pages, and Apple Silicon uses 16 KiB. Bigger pages mean fewer TLB entries are needed to cover the same memory.",
			"That is why a process's Virtual size can be hundreds of GiB: it's address space that has been reserved, not RAM that is being used. Physical memory is only assigned when a page is first touched (demand paging).",
		},
	},
	{
		title:  "Memory categories: App, Wired, Compressed, Cached, Free",
		os:     "darwin",
		source: "host_statistics64(HOST_VM_INFO64)",
		body: []string{
			"The kernel counts physical pages by state. pulse groups them the way Activity Monitor does:",
			"App = anonymous pages (heap, stacks) minus purgeable ones. Wired = pinned pages the kernel can never evict (kernel data structures, page tables, buffers being DMA'd). Compressed = RAM occupied by the memory compressor. Cached = file-backed pages plus purgeable memory. These are copies of data that already lives on disk, so the kernel can drop them instantly when needed. Free = truly unused.",
			"Used = App + Wired + Compressed. A small Free number is normal and healthy: unused RAM is wasted RAM, so macOS fills it with cache. What actually indicates trouble is memory pressure and swap activity.",
		},
	},
	{
		title:  "Memory categories: Apps, Kernel, zswap, Cache, Free",
		os:     "linux",
		source: "/proc/meminfo",
		body: []string{
			"Apps = AnonPages: anonymous memory owned by processes (heaps, stacks, private mappings). It can only be freed by swapping it out. Cache = Buffers + Cached + SReclaimable: the page cache of file contents, plus reclaimable kernel caches such as dentries and inodes. This is the \"buff/cache\" column of free(1). The kernel drops it whenever programs need the RAM. zswap = the compressed swap cache, when enabled. Kernel = everything else that isn't free: unreclaimable slab, page tables, kernel stacks, vmalloc, driver memory and reserved regions. Free = MemFree.",
			"A small Free number is normal: Linux deliberately fills idle RAM with cache. The number to watch is MemAvailable, shown as \"% avail\". It's the kernel's estimate of how much memory could be handed to programs without swapping.",
		},
	},
	{
		title:  "Memory compression",
		os:     "darwin",
		source: "host_statistics64 → compressor_page_count, total_uncompressed_pages_in_compressor",
		body: []string{
			"Before writing a page to disk, macOS tries compressing it in RAM (WKdm/LZ4-style algorithms run in microseconds, while an SSD write takes far longer). The Compressor line shows how much data is stored and how much RAM it occupies. For example, 9 GiB → 4 GiB is a 2.2× ratio.",
			"Compression trades CPU time for memory. Compressions/decompressions per second are another sign of pressure: the kernel is juggling more data than fits in RAM uncompressed.",
		},
	},
	{
		title:  "Compressed swap: zswap and zram",
		os:     "linux",
		source: "/proc/meminfo → Zswap, Zswapped · /proc/vmstat → zswpout, zswpin",
		body: []string{
			"zswap sits in front of a swap device. Pages about to be swapped out are compressed into a RAM pool instead, and only the oldest ones overflow to disk. The zswap line shows how much data is stored, how much RAM it occupies, and the ratio. zram is different: it's a compressed RAM disk used as a swap device (common on Fedora, ChromeOS and Android). Its use shows up as swap, not zswap.",
		},
	},
	{
		title:  "Memory pressure",
		os:     "darwin",
		source: "sysctl kern.memorystatus_vm_pressure_level, kern.memorystatus_level",
		body: []string{
			"Rather than a raw used-percentage, the kernel publishes its own judgement: Normal, Warning or Critical, plus an estimate of the percentage of memory still available. At Warning, apps are asked to free caches. At Critical, the kernel starts terminating idle processes (jetsam). It is the single best indicator of whether you need more RAM.",
		},
	},
	{
		title:  "Memory pressure: PSI (Pressure Stall Information)",
		os:     "linux",
		source: "/proc/pressure/memory → some avg10",
		body: []string{
			"Since kernel 4.20, Linux measures how much time tasks spend stalled waiting for memory: reclaiming pages, thrashing the page cache, or waiting on swap-in. \"some avg10\" is the percentage of the last 10 seconds in which at least one task was stalled. pulse shows Normal below 5%, Warning from 5%, and Critical from 25%. Unlike used-percentage, PSI measures the actual slowdown memory shortage is causing. It's what systemd-oomd and Android's low-memory killer act on.",
		},
	},
	{
		title:       "Page faults, page-ins, page-outs and swap",
		source:      "host_statistics64 → faults, pageins, pageouts, swapins, swapouts",
		linuxSource: "/proc/vmstat → pgfault, pgmajfault, pswpin, pswpout",
		body: []string{
			"A page fault happens when a program touches a virtual page that has no valid translation. Most faults are minor: the kernel just maps a zero-filled or already-cached page, which costs about a microsecond. Tens of thousands per second is normal.",
			"A page-in is a major fault that had to read from disk (for example, loading code from an executable). Page-outs write dirty pages to disk to free RAM. Sustained page-outs and swap-outs mean the working set no longer fits in RAM, and performance drops sharply. See the latency ladder in the System tab: DRAM is ~100 ns, while an SSD access is ~50,000 ns.",
		},
		linuxBody: []string{
			"A page fault happens when a program touches a virtual page that has no valid translation. Most faults are minor: the kernel maps a zero page, a copy-on-write copy, or a page already in the page cache, which costs about a microsecond. Tens of thousands per second is normal.",
			"pulse shows major faults (pgmajfault) as \"in\": faults that had to wait for disk. It shows swap-outs (pswpout) as \"out\": anonymous pages evicted to swap. Sustained swap-outs mean the working set no longer fits in RAM. See the latency ladder in the System tab: DRAM is ~100 ns, while an SSD access is ~50,000 ns.",
		},
	},
	{
		title:       "Footprint vs Resident vs Virtual",
		source:      "proc_pid_rusage(RUSAGE_INFO_V6) → ri_phys_footprint; pti_resident_size; pti_virtual_size",
		linuxSource: "/proc/[pid]/status → RssAnon, VmSwap · /proc/[pid]/stat → rss, vsize",
		body: []string{
			"Virtual is the address space that has been reserved. Resident (RSS) counts pages currently mapped in RAM, including shared libraries that many processes map at the same time, so summing RSS overcounts. Footprint is the kernel's estimate of memory this process is responsible for: its dirty private pages, including those currently compressed or swapped. pulse's MEM column shows footprint, the same figure as Activity Monitor's Memory column.",
		},
		linuxBody: []string{
			"Virtual (VSZ) is the address space that has been reserved. Resident (RSS) counts pages currently in RAM, including file-backed pages such as shared libraries that many processes map at the same time, so summing RSS across processes overcounts. pulse's MEM column shows a private figure instead: RssAnon (anonymous pages in RAM) + VmSwap (anonymous pages swapped out). That's the memory that would actually be freed if the process exited. The most exact metric, PSS from smaps_rollup, is much slower to read for every process.",
		},
	},
	{
		title:       "Threads, and which cores they run on",
		source:      "proc_pidinfo(PROC_PIDLISTTHREADIDS, PROC_PIDTHREADID64INFO); per core type: PROC_PIDTHREADCOUNTS",
		linuxSource: "/proc/[pid]/task/[tid]/stat → utime, stime, processor",
		body: []string{
			"A process is an address space and some resources; a thread is what actually runs. The scheduler places threads, not processes, on cores, so a process's CPU% is the sum of its threads': 250% means about two and a half threads kept busy. A program with one busy thread can never use more than 100%, however many cores the machine has.",
			"On Apple Silicon the scheduler chooses the kind of core from each thread's quality of service. Work the user is waiting for (user-interactive, user-initiated) goes to the performance cores; background work (indexing, backups) goes to the efficiency cores, which do less per cycle but use a fraction of the energy. The kernel counts each thread's time, cycles and instructions per core type, which is how the Threads page shows where each one ran.",
			"Threads are named by the program: com.apple.root.* are Grand Central Dispatch queues by priority, NSEventThread handles input, and unnamed threads are usually workers from a pool.",
		},
		linuxBody: []string{
			"A process is an address space and some resources; a thread is what actually runs. The scheduler places threads, not processes, on CPUs, so a process's CPU% is the sum of its threads': 250% means about two and a half threads kept busy. A program with one busy thread can never use more than 100%, however many cores the machine has.",
			"Linux gives each thread its own ID and a directory under /proc/[pid]/task. Its stat file says which CPU it last ran on: on a hybrid CPU that tells whether it was on a performance or an efficiency core, though a thread can migrate many times a second.",
		},
	},
	{
		title:       "The address space: a process's memory map",
		source:      "proc_pidinfo(PROC_PIDREGIONPATHINFO) region by region; VM_MEMORY_* tags",
		linuxSource: "/proc/[pid]/smaps → each mapping, its permissions, Rss and Swap",
		body: []string{
			"Every process sees its own private range of addresses, 2^47 bytes or more, and the kernel maps pieces of it, regions, onto RAM or files on demand. Each region has permissions: r-x for code, rw- for data, r-- for constants, --- for space that must never be touched.",
			"The program's code and the shared libraries are files mapped into memory; their pages are read from disk only when touched, and shared with every process using the same library. The heap is where malloc puts objects. Each thread has a stack, with a guard page below it that crashes the program cleanly on overflow instead of letting it corrupt the heap.",
			"That is why Virtual is so much larger than Resident: allocators and the runtime reserve huge ranges up front and touch only what they need. Only resident pages cost RAM. On macOS the libraries live in the dyld shared cache, one large region mapped into every app.",
		},
		linuxBody: []string{
			"Every process sees its own private range of addresses, 2^47 bytes on x86-64, and the kernel maps pieces of it, mappings, onto RAM or files on demand. Each has permissions: r-xp for code, rw-p for data, ---p for space that must never be touched (p for private, s for shared).",
			"The program's code and its .so libraries are files mapped into memory; their pages are read from disk only when touched, and shared with every process using the same library. [heap] is the classic malloc heap; large allocations, thread arenas and language runtimes (Go, Java, V8) use anonymous mappings instead, which pulse shows as Other. Each thread has a stack with a guard page below it.",
			"That is why VSZ is so much larger than RSS: allocators reserve address space up front and touch only what they need. Only resident pages cost RAM.",
		},
	},
	{
		title:       "File descriptors: files, sockets and pipes",
		source:      "proc_pidinfo(PROC_PIDLISTFDS) → proc_pidfdinfo(PROC_PIDFDVNODEPATHINFO, PROC_PIDFDSOCKETINFO)",
		linuxSource: "/proc/[pid]/fd/* links · /proc/[pid]/net/{tcp,tcp6,udp,udp6,unix} for socket addresses",
		body: []string{
			"A process reaches everything outside itself through file descriptors: small numbers that index a table the kernel keeps for it. 0, 1 and 2 are standard input, output and error; open() returns the lowest free number. The same table holds regular files, directories, devices, pipes to other processes, sockets and event queues, which is the Unix idea that everything is a file.",
			"For a TCP socket the state tells the story: listen is a server waiting for connections, established a live connection, time wait one that has closed but whose address is kept for a while so late packets are not mistaken for a new connection. A process has a limit on open descriptors (ulimit -n), and running out makes open and accept fail.",
		},
	},
	{
		title:  "IPC: instructions per cycle",
		os:     "darwin",
		source: "proc_pid_rusage(RUSAGE_INFO_V6) → ri_instructions, ri_cycles (hardware performance counters)",
		body: []string{
			"Every core has performance monitoring counters (PMCs) that count retired instructions and elapsed clock cycles. The kernel saves them on every context switch, so each process gets its own totals. IPC = Δinstructions ÷ Δcycles.",
			"Modern cores are superscalar and out-of-order: they decode several instructions per cycle and execute independent ones in parallel, so IPC can be well above 1. High IPC (green, 2.5+) means the pipeline is well fed, for example in tight compute loops or compression. Low IPC (below 1) usually means the core is stalled: waiting on cache misses to DRAM, mispredicted branches, or dependency chains. The same code can show very different IPC depending on its memory access pattern, which makes this one of the most useful numbers for learning computer architecture.",
		},
	},
	{
		title:       "Context switches and system calls",
		source:      "proc_pidinfo → pti_csw, pti_syscalls_unix, pti_syscalls_mach",
		linuxSource: "/proc/[pid]/status → voluntary_ctxt_switches, nonvoluntary_ctxt_switches",
		body: []string{
			"A system call is a controlled jump from user mode into the kernel (the svc instruction on ARM64) to ask for a service: read a file, allocate memory, send a packet. macOS has two families: BSD (Unix) syscalls and Mach traps/messages.",
			"A context switch happens when the scheduler takes a core away from one thread and gives it to another. That can be voluntary (the thread blocked on I/O or a lock) or involuntary (its time slice expired). Each switch costs a few microseconds and pollutes caches and TLBs. A very high rate suggests lock contention or an overly chatty I/O pattern.",
		},
		linuxBody: []string{
			"A context switch happens when the scheduler takes a core away from one thread and gives it to another. Linux counts two kinds separately: voluntary switches, where the thread blocked on I/O, a lock or sleep, and nonvoluntary ones, where its time slice ran out or a higher-priority task preempted it. pulse shows their sum. Each switch costs a few microseconds and pollutes caches and TLBs. Many nonvoluntary switches mean CPU contention, and many voluntary ones mean a chatty I/O or locking pattern.",
			"System calls (syscall on x86-64, svc on ARM64) aren't counted per process by Linux without tracing (perf, strace, eBPF), so pulse doesn't show them on Linux.",
		},
	},
	{
		title:       "Process states",
		source:      "proc_bsdinfo.pbi_status + Mach task running-thread count",
		linuxSource: "/proc/[pid]/stat → state (field 3)",
		body: []string{
			"R running: at least one thread is on a core or ready to be. S sleeping: all threads are blocked waiting for something (I/O, a timer, a message). Most processes are asleep almost all the time. T stopped: suspended by a signal (Ctrl-Z, a debugger). Z zombie: the process has exited, but its parent has not yet called wait() to collect its exit status. Only a process-table slot remains. ? unknown: the kernel won't reveal thread state for another user's process unless you are root.",
		},
		linuxBody: []string{
			"R running or runnable. S interruptible sleep: waiting for an event, and wakes up on a signal. D uninterruptible sleep: waiting inside the kernel, usually on disk or network filesystem I/O. It ignores signals, even SIGKILL, until the I/O completes. Many D processes usually mean a struggling disk or a hung NFS mount. T stopped (Ctrl-Z or a debugger). Z zombie: exited, but the parent hasn't called wait() yet. I idle kernel thread.",
		},
	},
	{
		title:  "Kernel threads",
		os:     "linux",
		source: "/proc/[pid]/stat → flags & PF_KTHREAD",
		body: []string{
			"Names in [brackets] are kernel threads: tasks that run entirely in kernel space with no user address space, so they use no user memory. All of them descend from kthreadd (PID 2). Examples: kworker/N:M runs deferred work queued by drivers and subsystems. ksoftirqd/N processes soft interrupts such as network packets when they pile up. kswapd0 reclaims memory under pressure. If kswapd is busy, you're short on RAM. jbd2 writes the ext4 journal.",
		},
	},
	{
		title:  "Signals: SIGTERM vs SIGKILL",
		source: "kill(2)",
		body: []string{
			"x sends SIGTERM, a polite request: the process can catch it, save state, and exit cleanly. X sends SIGKILL, which cannot be caught or ignored: the kernel tears the process down immediately, with no cleanup, flushed buffers or removed temp files. Always try SIGTERM first. You can only signal processes you own unless you run as root.",
		},
	},
	{
		title:       "Disk I/O: throughput, IOPS and latency",
		source:      "IOKit IOBlockStorageDriver → Statistics (bytes, operations, total time)",
		linuxSource: "/proc/diskstats (whole disks only) · /proc/[pid]/io → read_bytes, write_bytes",
		body: []string{
			"Three different questions: How much data is moving? (MiB/s). How many separate requests? (IOPS). How long does each one take? (average latency = Δtotal time ÷ Δoperations). Many small random reads can saturate a disk at low MiB/s, while one sequential stream can hit GiB/s with few operations.",
		},
		linuxBody: []string{
			"Three different questions: How much data is moving? (MiB/s). How many separate requests? (IOPS). How long does each one take? (average latency = Δtime spent ÷ Δoperations). Many small random reads can saturate a disk at low MiB/s, while one sequential stream can hit GiB/s with few operations.",
			"pulse only sums whole physical disks (sda, nvme0n1, vda, mmcblk0). Partitions, LVM/device-mapper, md RAID and loop devices sit on top of them, and counting them too would double-count every byte. A low-level detail: diskstats always counts in 512-byte sectors, whatever the device's real sector size.",
		},
	},
	{
		title:  "Disk space",
		source: "statfs(2) on each mounted volume",
		body: []string{
			"Used and available space come from statfs for each mounted volume. They need not add up to the total: ext4 keeps 5% in reserve for root, and the APFS volumes of a Mac share one container, so several of them report the same free space.",
			"When a disk fills, writes fail: logs stop, databases refuse to commit, and apps can lose work while saving. The What's happening card warns when a volume larger than 1 GiB is 90% full and alerts at 97%.",
		},
	},
	{
		title:       "Network counters",
		source:      "sysctl(CTL_NET, PF_ROUTE, NET_RT_IFLIST2) → if_data64",
		linuxSource: "/proc/net/dev · /sys/class/net/<if>/{flags,device}",
		body: []string{
			"Byte and packet counters for each interface, summed over every interface that is up except loopback (lo0, traffic to yourself). pulse deliberately reads the 64-bit counters: the classic getifaddrs() if_data struct uses 32-bit fields, which wrap around after 4 GiB and make a naive rate calculation go negative.",
		},
		linuxBody: []string{
			"Byte and packet counters for each interface that is up, except loopback (lo). Software interfaces such as docker0, br-*, veth* and virbr* forward traffic that also crosses a physical NIC, so including them would double-count it. pulse ignores interfaces without a hardware device behind them, unless there are no hardware interfaces at all, as inside a container, where eth0 is itself a veth.",
		},
	},
	{
		title:       "Top consumers, and traffic per process",
		source:      "proc_pidinfo, proc_pid_rusage · NetworkStatistics (NStatManager)",
		linuxSource: "/proc/[pid]/{stat,status,io}",
		body: []string{
			"Press v on the Overview to see which processes the CPU, memory, disk and network go to. Each percentage is a share of what all the processes pulse can see use, not of what the machine has: 80% of a tiny amount of traffic is still tiny. Without sudo, macOS hides the CPU, memory and disk use of other users' processes, so each card says how many are missing.",
			"Traffic needs a different route, because the kernel counts bytes per connection and not per process. NetworkStatistics, the private framework behind nettop, reports each connection's counters and its process, and pulse adds them up. It leaves out loopback, traffic between programs on this Mac. When a system service connects on an app's behalf, the traffic counts for the app. The sum rarely equals the interface's rate: that includes packet headers and traffic that belongs to no process, and a VPN moves each byte twice, once for the app and once for the VPN.",
		},
		linuxBody: []string{
			"Press v on the Overview to see which processes the CPU, memory and disk go to. Each percentage is a share of what all the processes pulse can see use, not of what the machine has. Without root, Linux hides the disk I/O of other users' processes.",
			"Linux keeps no traffic counters per process: /proc/net/dev counts per interface, and /proc/[pid]/net/dev, despite its name, shows the interfaces of the process's network namespace. Tools that show traffic per process capture packets or load eBPF programs, both of which need root, so pulse leaves it out.",
		},
	},
	{
		title:  "Power per process",
		os:     "darwin",
		source: "proc_pid_rusage(RUSAGE_INFO_V6) → ri_energy_nj",
		body: []string{
			"The kernel estimates the energy, in nanojoules, consumed on behalf of each process from per-core energy models and performance counters. Energy ÷ time = power: ΔnJ ÷ Δs × 10⁻⁹ gives watts. Sort by POWER (w) to see what's draining your battery. It's often not the process with the highest CPU%, because work on efficiency cores costs far fewer joules per instruction.",
			"These are estimates billed to processes, so they add up to less than the machine draws: displays, SSD, radios, memory refresh and voltage-regulator losses belong to no process. The Energy tab shows both.",
		},
	},
	{
		title:       "Measured power: SMC, IOReport and RAPL",
		source:      "AppleSMC key PSTR · IOReport \"Energy Model\" channels",
		linuxSource: "/sys/class/powercap/intel-rapl:*/energy_uj",
		body: []string{
			"The System Management Controller measures current and voltage where power enters the logic board; its PSTR key is the whole machine's draw in watts. Inside the chip, the power manager keeps energy counters per domain (CPU, GPU, Neural Engine, DRAM) that IOReport, the private framework behind powermetrics, publishes. Which domains exist depends on the chip and macOS version, so pulse shows whatever is there.",
			"Power is energy ÷ time. A counter-based domain gives the true average over the interval, however spiky the load; a gauge like PSTR is one instantaneous reading. The domains are parts of the SMC total, which also includes everything outside the chip.",
		},
		linuxBody: []string{
			"Intel (since Sandy Bridge) and AMD (since Zen) CPUs keep Running Average Power Limit energy counters: package (cores, caches, memory controller, integrated GPU), its parts (core, uncore) and sometimes DRAM or the whole platform (psys). The counters are 32-bit-ish and wrap every few minutes under load, so pulse watches for the wrap and keeps a 64-bit total.",
			"Since 2020 most distributions let only root read them: the PLATYPUS attack (CVE-2020-8694) showed that fine-grained energy readings leak information about what other code is computing, even cryptographic keys. Run `sudo pulse` to see package power.",
		},
	},
	{
		title:       "GPU utilisation",
		source:      "IOKit IOAccelerator → PerformanceStatistics → Device Utilization %",
		linuxSource: "/sys/class/drm/cardN/device/gpu_busy_percent (amdgpu)",
		body: []string{
			"A GPU is busy when any of its engines has work queued; the driver samples that over a short window and publishes a percentage. It says nothing about how much of the GPU's parallel width is used: one small shader keeping the GPU awake reads the same as a game saturating every core. On Apple Silicon the GPU shares the unified memory with the CPU, and \"in use\" is the memory the GPU driver has mapped.",
		},
		linuxBody: []string{
			"A GPU is busy when any of its engines has work queued; the driver samples that and publishes a percentage. The amdgpu driver exposes it as a plain file. Intel's i915 needs perf events and NVIDIA's driver needs its NVML library, so pulse shows GPU load for AMD GPUs only.",
		},
	},
	{
		title:       "Heat: temperatures, fans and thermal pressure",
		source:      "SMC keys T* (temperatures), F0Ac/F0Mn/F0Mx (fan) · notify com.apple.system.thermalpressurelevel",
		linuxSource: "/sys/class/hwmon · /sys/class/thermal · cpuN/thermal_throttle/core_throttle_count",
		body: []string{
			"A chip turns nearly all the power it draws into heat. Its temperature rises until the heat sink and fans carry heat away as fast as it arrives, so under sustained load a chip settles at a temperature set by its power and its cooling. The fan speeds up first; only when that is not enough does the system slow the chip down.",
			"The System Management Controller reads dozens of sensors and drives the fans. Its keys follow a pattern: Tp and Te for the performance and efficiency cores, Tg for the GPU, TH for the SSD. Apple does not document them and they change between chips, so pulse groups sensors by these prefixes and leaves the rest out. The hottest sensor of a busy Apple Silicon chip often reads 90 to 105 °C, and that is by design.",
			"What matters more is macOS's own verdict, thermal pressure: nominal, moderate, heavy, trapping or sleeping. Above nominal, the system lowers clock speeds and may keep cores occupied on purpose so apps cannot heat them further, which shows up as kernel_task using CPU. Apps read the same verdict through ProcessInfo.thermalState.",
		},
		linuxBody: []string{
			"A chip turns nearly all the power it draws into heat. Its temperature rises until the heat sink and fans carry heat away as fast as it arrives, so under sustained load a chip settles at a temperature set by its power and its cooling. The fan speeds up first; only when that is not enough does the chip slow itself down.",
			"Linux publishes sensors through hwmon drivers (coretemp and k10temp for Intel and AMD CPUs, amdgpu, nvme and others) and, on many ARM boards, thermal zones instead. pulse groups them by driver. Laptops and desktops report fans through hwmon too; servers often hide both behind their management controller.",
			"There is no single pressure verdict on Linux. Intel CPUs count every time a core slowed down for heat in thermal_throttle/core_throttle_count, and pulse shows the rate: any steady rate above zero means the cooling cannot keep up.",
		},
	},
	{
		title:  "Containers and cgroups",
		os:     "linux",
		source: "/proc/self/cgroup · /sys/fs/cgroup/…/{memory.max, memory.current, cpu.max, cpu.stat}",
		body: []string{
			"A container is ordinary processes in a control group. The kernel enforces the group's limits, but /proc/meminfo and /proc/stat still describe the whole host, so tools that only read those show a container capped at 2 GiB on a 64 GiB host as nearly empty, right up to the OOM kill. pulse reads its own cgroup's limits, walking up the hierarchy because a limit on any ancestor applies, and shows usage against the tightest one.",
			"Memory usage is the working set: the memory charged to the cgroup minus inactive file cache the kernel can drop first, the figure docker stats and kubectl top use. A CPU limit is a quota: 1.5 CPUs means 150 ms of CPU time per 100 ms period. A cgroup that uses its quota early in a period is throttled, paused until the next one, which shows up as latency spikes rather than as high CPU%. pulse shows the share of periods that were throttled.",
		},
	},
	{
		title:       "Why some values show —",
		source:      "macOS process-inspection privilege checks",
		linuxSource: "ptrace access mode checks on /proc/[pid]/io and /proc/[pid]/exe",
		body: []string{
			"Reading another process's Mach task information requires the same user ID or root. For processes owned by root or system daemons, pulse can still see the name, PID, parent and owner (BSD info is public), but CPU time, memory, threads, I/O and counters are withheld. Run `sudo pulse` to see everything. pulse only reads data and never needs elevated rights for its own operation.",
		},
		linuxBody: []string{
			"Linux is more open than macOS: CPU time, memory, threads, state and the command line of every process are world-readable in /proc. Per-process disk I/O and the executable path are protected by the same check ptrace uses (same user, or CAP_SYS_PTRACE). So other users' processes show — for READ/s and WRITE/s. Run `sudo pulse` to see everything. Kernel threads show — for memory because they have no user address space at all.",
		},
	},
}

// renderLearn lays out the topics that apply to goos, with that
// platform's sources and wording.
func renderLearn(w int, goos string) string {
	var out []learn.Topic
	for _, t := range topics {
		if t.os != "" && t.os != goos {
			continue
		}
		lt := learn.Topic{Title: t.title, Source: t.source, Body: t.body}
		if goos == "linux" {
			if t.linuxSource != "" {
				lt.Source = t.linuxSource
			}
			if t.linuxBody != nil {
				lt.Body = t.linuxBody
			}
		}
		out = append(out, lt)
	}
	return learn.Render("What every number means, and where it comes from in the kernel.", out, w)
}

func (m Model) viewLearn(w, h int) string {
	body := strings.Split(m.learn.View(), "\n")
	info := style.S.Muted.Render(format.Percent(m.learn.ScrollPercent() * 100))
	return widget.Card("Learn", info, body, w, h, false)
}
