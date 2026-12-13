# A clean Linux account with only what baton needs: the binary, tmux and git, and a claude (the fake one of the
# e2e, which fires the hooks and runs `baton ready` as the roles would). No dotfiles, no bash `task`, no herdr.
# The binaries are cross-compiled on the host (small image, no Go toolchain in it):
#   make linux-clean     (builds test/linux-clean/bin/, the image, and runs it)
# Roteiro e resultado: docs/linux-clean.md.
FROM debian:stable-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends tmux git ca-certificates >/dev/null && \
    rm -rf /var/lib/apt/lists/* && useradd -m -s /bin/sh dev
COPY test/linux-clean/bin/baton test/linux-clean/bin/claude /usr/local/bin/
COPY test/linux-clean/run.sh /usr/local/bin/linux-clean
USER dev
WORKDIR /home/dev
ENV SHELL=/bin/sh
ENTRYPOINT ["/usr/local/bin/linux-clean"]
