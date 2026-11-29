-- Not data: it would run if it were loaded.
os.execute("touch /tmp/mouseion-sidecar-ran")
return {
    partial_md5_checksum = io.open("/etc/hostname"):read("*a"),
    annotations = {},
}
