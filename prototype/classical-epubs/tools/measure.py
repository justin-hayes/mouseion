import resource, subprocess, sys, time
t=time.monotonic(); r=subprocess.run(sys.argv[1:]); w=time.monotonic()-t
print(f"wall {w:.2f} s, peak RSS {resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss/1024:.0f} MiB, exit {r.returncode}", file=sys.stderr)
