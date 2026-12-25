# The dictionary index image carries data only: no shell and no entrypoint.
# The build context root holds dictionary-index.sqlite, the generated
# ATTRIBUTION file and licenses/ from deploy/dictionary/licenses. All files are
# world-readable so the unprivileged web container can read the index and the
# attribution/licence texts through a read-only image volume.
FROM scratch
COPY dictionary-index.sqlite /dictionary-index.sqlite
COPY ATTRIBUTION /ATTRIBUTION
COPY licenses /licenses
# The image runs no process; a non-root numeric user keeps scanners and any
# accidental exec from defaulting to root.
USER 65532:65532
