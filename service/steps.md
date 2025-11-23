./rxd -bind 127.0.0.1:9000 -outdir ./inbox -n 10 -k 3 -shard 64000

go build -o txd ./cmd/txd
./txd -dst 127.0.0.1:9000 -file "/home/acer/Downloads/Telegram Desktop/test2.mkv" -n 10 -k 3 -shard 64000 -mbps 900

./rxd -bind 127.0.0.1:9000 -outdir ./inbox -shard 1400 -n 10 -k 3 -workers 4

sudo sysctl -w net.core.rmem_max=$((512*1024*1024))
sudo sysctl -w net.core.rmem_default=$((64*1024*1024))
sudo sysctl -w net.core.netdev_max_backlog=100000

./txd -dst 127.0.0.1:9000 -file "/home/acer/Downloads/Telegram Desktop/test26000.zip" -shard 1400 -n 10 -k 3 -mbps 900

./rxd -bind 127.0.0.1:9000 -outdir ./inbox -shard 1400 -n 10 -k 3 -workers 4

./rxd -bind 127.0.0.1:9000 -outdir /home/acer/Office/DD/web-receiver/appdata/incoming -shard 1400 -n 10 -k 3 -workers 4

go build -o hashtime ./cmd/hashtime
./hashtime bench_test.dat
