#!/bin/bash -e
# SPDX-License-Identifier: AGPL-3.0-only
# the board files (deploy/board/bundle.sh, put in files/ by build.sh) into the image, and an example setup code on the boot
# partition
install -d "${ROOTFS_DIR}/var/tmp/cloud"
install -m 0644 files/cloud-board.tar.gz "${ROOTFS_DIR}/var/tmp/cloud/"
install -m 0755 files/phehost-linux-arm64 files/install.sh "${ROOTFS_DIR}/var/tmp/cloud/"
install -m 0644 files/cloud-setup.txt.example "${ROOTFS_DIR}/boot/firmware/cloud-setup.txt.example"
# Pi 5: the 4K-page kernel (kernel8.img) instead of the 16K-page kernel_2712.img, which Android (the Android feature) cannot run on
printf '\n[pi5]\nkernel=kernel8.img\n[all]\n' >> "${ROOTFS_DIR}/boot/firmware/config.txt"
