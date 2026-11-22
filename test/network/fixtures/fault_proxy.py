#!/usr/bin/env python3
"""TCP proxy with fault injection, used by scripts/dev/test_integration_device_network.sh.

usage: fault_proxy.py <listen-port> <target-port>

Signals switch the mode (TLS stays end-to-end; this only moves bytes):
  SIGHUP  normal    - forward traffic
  SIGUSR2 refuse    - close every open connection and reject new ones (hard drop: FIN/RST)
  SIGUSR1 blackhole - keep connections open but discard all data in both directions, and accept
                      (but ignore) new ones (silent drop: no FIN/RST, like a dead cable)
"""
import asyncio
import signal
import sys

LISTEN, TARGET = int(sys.argv[1]), int(sys.argv[2])
mode = 'normal'
writers = set()


def close(w):
    try:
        w.close()
    except Exception:
        pass


async def pipe(reader, writer):
    try:
        while True:
            data = await reader.read(65536)
            if not data:
                break
            if mode == 'normal':
                writer.write(data)
                await writer.drain()
    except Exception:
        pass
    finally:
        if mode != 'blackhole':
            close(writer)


async def handle(client_r, client_w):
    if mode == 'refuse':
        close(client_w)
        return
    if mode == 'blackhole':
        writers.add(client_w)
        try:
            while await client_r.read(65536):
                pass
        except Exception:
            pass
        return
    try:
        target_r, target_w = await asyncio.open_connection('127.0.0.1', TARGET)
    except Exception:
        close(client_w)
        return
    writers.update((client_w, target_w))
    await asyncio.gather(pipe(client_r, target_w), pipe(target_r, client_w))


def set_mode(new_mode):
    global mode
    mode = new_mode
    print('PROXY mode ->', new_mode, flush=True)
    if new_mode == 'refuse':
        for w in list(writers):
            close(w)
        writers.clear()


async def main():
    loop = asyncio.get_running_loop()
    loop.add_signal_handler(signal.SIGHUP, lambda: set_mode('normal'))
    loop.add_signal_handler(signal.SIGUSR2, lambda: set_mode('refuse'))
    loop.add_signal_handler(signal.SIGUSR1, lambda: set_mode('blackhole'))
    server = await asyncio.start_server(handle, '127.0.0.1', LISTEN)
    print('proxy up', LISTEN, '->', TARGET, flush=True)
    async with server:
        await server.serve_forever()

asyncio.run(main())
