# A session as GNOME's or KDE's shares its screen: a session bus, PipeWire with WirePlumber; GStreamer to make a
# screen's stream and Sway for the session's outputs, behind the test's fake xdg-desktop-portal; and Mutter (GNOME's
# compositor, run headless) for GNOME's own remote desktop API. inaba-desktop-helper's integration tests run in it; see
# docs/ai/testing-desktop.md.
FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends sway mutter dbus pipewire \
    pipewire-bin wireplumber gstreamer1.0-pipewire gstreamer1.0-plugins-base gstreamer1.0-tools \
    && rm -rf /var/lib/apt/lists/*
RUN useradd -m tester
USER tester
