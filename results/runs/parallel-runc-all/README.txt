$ sudo ./bin/envfarm-linux-arm64 run -n 200 -tapes tasks/fixtest/tapes -out results/runs/parallel-runc-all -runtime runc -mode replay -slots 200 -capacity-mem 12800 -capacity-cpu 50000
No output: the VM (5901 MiB, 5.8 GiB) ran out of memory. This run predates the review fixes (an earlier commit
than the other runs here). Kernel log from the VM after the run:
  Out of memory: Killed process 129974 (runc) total-vm:2124812kB, anon-rss:27288kB, file-rss:1328kB, shmem-rss:0kB, UID:0 pgtables:220kB oom_score_adj:0
  oom-kill:constraint=CONSTRAINT_NONE,nodemask=(null),cpuset=1,mems_allowed=0,global_oom,task_memcg=/user.slice/user-<uid>.slice/session-<n>.scope,task=runc
Each runc-named process holds about 26 MiB outside the sandbox cgroups (results/shim/runtime-process-rss.txt), and
the one the OOM killer took held 28 MiB. At 200 sandboxes that is several GiB on top of the ~17 MiB each sandbox
uses, more than the VM has. crun's process holds about 2.4 MiB: see results/runs/parallel-crun-all.
