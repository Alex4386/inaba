# A current Sway (Arch): ext-image-copy-capture with its cursor session, besides the wlroots protocols.
# The Wayland integration tests run in it; see docs/ai/testing-desktop.md.
FROM archlinux:latest
# Sway's file capability (cap_sys_nice, for its realtime priority) is one a container lacks, which would stop it
# starting.
RUN pacman -Syu --noconfirm --needed sway swaybg wev && pacman -Scc --noconfirm && setcap -r /usr/bin/sway
RUN useradd -m tester
USER tester
