# Sway 1.9 (Ubuntu 24.04): wlr-screencopy, wlr-virtual-pointer and virtual-keyboard, no ext-image-copy-capture.
# The Wayland integration tests run in it; see docs/ai/testing-desktop.md.
FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends sway swaybg wev \
    && rm -rf /var/lib/apt/lists/*
RUN useradd -m tester
USER tester
