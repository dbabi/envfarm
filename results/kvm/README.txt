gVisor on KVM (runsc --platform=kvm) under nested virtualization, envfarm VM (vz, nestedVirtualization: true)
on an Apple M5 Pro, macOS 26. 2026-11-29, before the review fixes (an earlier commit than the other results).

/dev/kvm is present in the VM (results/00-vm-probe.txt).

1. probe-runsc-kvm.txt: `envfarm probe -runtime runsc-kvm` passes. The network is loopback only, 1 pid is visible,
   no cross-sandbox files are found, and unshare gets EPERM. The fork bomb and memhog are OOM-killed at 64 MiB, the
   timeout fires and the disk cap gives ENOSPC. These sandboxes ran one after another. The four budget probes took
   10-18 s each on KVM. On systrap they take 2.9-6.2 s in results/probe/runsc.txt, which ran while the Mac's load
   average was above 20 (results/host-load.txt); the 1 s timeout probe took 1.1 s on both. This probe set predates the host-listener and snapshot-unchanged checks.
2. replay-runsc-kvm-16/: the 200-episode replay at 16 concurrent killed the VM. Virtualization.framework moved it to
   VirtualMachineStateError (vz-crash-runsc-kvm.txt), and no results were written.
3. replay-runsc-kvm-1/: after a restart, a 40-episode replay one at a time (-n 40 -slots 1). I stopped it before it
   wrote a summary. The timer stalls the kernel logged during it are in dmesg-timer-stalls.txt.
4. replay-runsc-kvm-4/: started by the same loop and stopped at once.

Conclusion: on this Mac, the KVM platform works for single sandboxes but isn't usable for throughput runs. The
runsc-kvm and Firecracker measurements wait for an x86 KVM host (issue #7).
