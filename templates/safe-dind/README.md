# Safe DinD Template (Nested Containers Inside MicroVM)

Runs static Linux `likedocker` inside a hardware-isolated Firecracker KVM or Apple Silicon `Go vz` MicroVM so coding agents can spin up isolated PostgreSQL, Redis, or MinIO test stacks via `likedocker run` / `likedocker pipeline run` with **zero host socket exposure**.
