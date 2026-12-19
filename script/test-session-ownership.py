#!/usr/bin/env python3
"""Linux real-CLI/PTY exclusive-session acceptance; Python standard library only.

Run: python3 script/test-session-ownership.py [--binary /path/to/pik]
All HOME/agent/cwd/session/RPC data and the optional build live in a temporary
root. --keep preserves that root for failure investigation (never credentials).
"""
import argparse
import fcntl
import importlib.util
import json
import os
import pathlib
import re
import select
import shlex
import signal
import struct
import subprocess
import sys
import tempfile
import termios
import time

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('goui_screen_fixture', ROOT / 'script/test-ui.py')
screen_module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(screen_module)
Screen = screen_module.Screen


def identity(pid):
    try:
        fields = pathlib.Path(f'/proc/{pid}/stat').read_text().rsplit(')', 1)[1].split()
        return fields[19] if fields[0] != 'Z' else None
    except (FileNotFoundError, ProcessLookupError):
        return None


def idle_screen(text):
    return '空闲' in text and ('-- INSERT --' in text or '-- NORMAL --' in text) and not any(label in text for label in (
        '正在关闭会话', '正在启动 Pi'))


class Terminal:
    def __init__(self, suite, name, saved=True):
        self.suite, self.name = suite, name
        self.master, self.slave = os.openpty()
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack('HHHH', 42, 150, 0, 0))
        self.screen, self.raw = Screen(150, 42), bytearray()
        args = [str(suite.binary), '--cwd', str(suite.root / 'cwd')]
        if saved:
            args += ['--session', str(suite.session)]
        args += ['--', '--offline']
        self.p = subprocess.Popen(args, env=suite.env, stdin=self.slave, stdout=self.slave,
                                  stderr=self.slave, start_new_session=True)
        suite.terminals.append(self)
        suite.owned[self.p.pid] = identity(self.p.pid)

    def send(self, text):
        os.write(self.master, text.encode() if isinstance(text, str) else text)
        self.suite.pump(.15)

    def submit(self, draft=''):
        if draft:
            if '-- NORMAL --' in self.editor:
                self.send('i')
            self.send(draft)
        if '-- INSERT --' in self.editor:
            self.send(b'\x1b')
        self.send('W')

    @property
    def text(self):
        return self.screen.text

    @property
    def editor(self):
        return '\n'.join(self.text.splitlines()[-9:])

    @property
    def working(self):
        match = re.search(r'(\d+) 轮 · ↑([\d.kM]+) ↓([\d.kM]+) · ([\d.]+) TPS · (?:(\d+)m)?(\d+)s', self.text)
        if not match:
            return None
        turns, inputs, outputs, tps, minutes, seconds = match.groups()
        return {'turns': int(turns), 'input': inputs, 'output': outputs, 'tps': float(tps),
                'seconds': int(minutes or 0) * 60 + int(seconds)}

    def visible(self, text):
        self.suite.wait(lambda: text in self.text, f'{self.name}: visible {text!r}')

    def idle(self):
        self.suite.wait(lambda: idle_screen(self.text), self.name + ': UI idle')

    def quit(self):
        # A read-only draft stays intact until this explicit close confirmation.
        self.send(b'\x04')
        self.suite.wait(lambda: self.p.poll() is not None or '关闭会话' in self.text,
                        f'{self.name}: exit or draft confirmation')
        if self.p.poll() is None:
            self.send(b'\x1b[B\r')
        self.suite.wait(lambda: self.p.poll() is not None, f'{self.name}: graceful exit')
        assert self.p.returncode == 0, f'{self.name}: exit={self.p.returncode}'


class Suite:
    def __init__(self, root, binary):
        self.root, self.binary = root, binary
        self.terminals, self.owned, self.results = [], {}, []
        for name in ('home', 'agent', 'cwd', 'tmp', 'helpers'):
            (root / name).mkdir()
        self.registry = (root / 'home').resolve() / '.pi' / 'goui-locks'
        self.session = root / 'session.jsonl'
        self.session.write_text(json.dumps({'type': 'session', 'version': 3, 'id': 'ownership-e2e',
                                           'timestamp': '2026-01-01T00:00:00Z', 'cwd': str(root / 'cwd')}) + '\n' + json.dumps({
                                               'type': 'message', 'id': 'seed', 'parentId': None,
                                               'message': {'role': 'assistant', 'content': [{'type': 'text', 'text': 'SAVED-SESSION'}],
                                                           'timestamp': 1700000000000, 'stopReason': 'stop'}}) + '\n')
        wrapper = root / 'helpers/fake-pi'
        wrapper.write_text('#!/bin/sh\nexec ' + shlex.quote(sys.executable) + ' ' +
                           shlex.quote(str(ROOT / 'tests/session_rpc.py')) + ' "$@"\n')
        wrapper.chmod(0o700)
        self.env = os.environ.copy()
        for key in ('PI_SESSION_ID', 'PI_SESSION_FILE', 'TMUX', 'TMUX_PANE', 'STY', 'DISPLAY',
                    'WAYLAND_DISPLAY', 'SSH_AUTH_SOCK'):
            self.env.pop(key, None)
        self.env.update(HOME=str(root / 'home'), PI_CODING_AGENT_DIR=str(root / 'agent'),
                        PI_BIN=str(wrapper), GOUI_SESSION_TEST_ROOT=str(root), PI_OFFLINE='1', PIK_IM_SWITCH='0', TMPDIR=str(root / 'tmp'),
                        XDG_CONFIG_HOME=str(root / 'home'), TERM='xterm-256color', COLORTERM='truecolor')

    def wire(self, kind=None):
        path = self.root / 'wire.jsonl'
        records = [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []
        return [r for r in records if kind is None or r['kind'] == kind]

    def commands(self, typ):
        return [r['command'] for r in self.wire('command') if r['command']['type'] == typ]

    def remember(self):
        # Only fixture logs from this private test root identify owned children.
        for record in self.wire('start'):
            self.owned[record['pid']] = record['birth']

    def pump(self, seconds=.1):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            readers = {t.master: t for t in self.terminals}
            ready, _, _ = select.select(list(readers), [], [], min(.04, max(0, deadline-time.monotonic())))
            for fd in ready:
                terminal = readers[fd]
                try:
                    data = os.read(fd, 65536)
                except OSError:
                    continue
                terminal.raw.extend(data)
                terminal.screen.feed(data)
                for query, reply in ((b'\x1b[6n', b'\x1b[1;1R'), (b'\x1b[c', b'\x1b[?1;2c'),
                                     (b'\x1b[?u', b'\x1b[?1u')):
                    if query in data:
                        os.write(fd, reply)
            self.remember()

    def wait(self, predicate, description, timeout=12):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            self.pump()
            if predicate():
                return
        self.dump()
        raise AssertionError(description + '\n' + '\n'.join(t.name + ':\n' + t.text for t in self.terminals))

    def control(self, pid, typ, **fields):
        with (self.root / 'control.jsonl').open('a') as out:
            out.write(json.dumps({'pid': pid, 'type': typ, **fields}) + '\n')

    def event(self, pid, **event):
        self.control(pid, 'event', event={'type': 'extension_ui_request', **event})

    def checkpoint(self, name):
        self.results.append(name)
        print('PASS:', name, flush=True)

    def dump(self):
        for t in self.terminals:
            (self.root / f'{t.name}.screen.txt').write_text(t.text)
            (self.root / f'{t.name}.terminal.bin').write_bytes(t.raw)

    def cleanup(self):
        self.remember()
        self.dump()
        # Resume only our stopped children, then close them. Do not kill by name.
        for pid, birth in list(self.owned.items()):
            if birth and identity(pid) == birth:
                try:
                    os.kill(pid, signal.SIGCONT)
                    os.kill(pid, signal.SIGTERM)
                except ProcessLookupError:
                    pass
        time.sleep(.4)
        for pid, birth in list(self.owned.items()):
            if birth and identity(pid) == birth:
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
        for t in self.terminals:
            try:
                t.p.wait(timeout=4)
            finally:
                os.close(t.master)
                os.close(t.slave)

    def run_mode(self):
        config = self.root / 'agent/codex-fast.json'
        config.write_text(json.dumps({'level': 'fast'}))
        a, b = Terminal(self, 'mode-a'), Terminal(self, 'mode-b')
        for terminal in (a, b):
            terminal.visible('fast x2.5')
        assert not self.wire('start'), 'cold Mode display started a writer'

        def mouse(terminal, label, button):
            for y, row in enumerate(terminal.screen.cells):
                for x in range(len(row)):
                    if ''.join(row[x:]).startswith(label):
                        terminal.send(f'\x1b[<{button};{x+1};{y+1}M')
                        return
            raise AssertionError(label + ' missing from ' + terminal.text)

        mouse(a, 'fast x2.5', 35)  # hover, then choose from the cold sidebar
        a.visible('ultrafast x8')
        mouse(a, 'ultrafast x8', 0)
        self.wait(lambda: json.loads(config.read_text())['level'] == 'ultrafast', 'A saved startup default')
        a.idle()
        a.visible('ultrafast x8')
        b.visible('fast x2.5')
        b.visible('只读')
        for n in range(2):
            a.submit(f'instance-a-{n}')
            self.wait(lambda n=n: len(self.wire('mode_at_prompt')) == n+1, 'A did not send on resident backend')
            observed = self.wire('mode_at_prompt')[-1]
            assert observed['level'] == 'ultrafast', observed
            self.control(observed['pid'], 'finish')
            a.idle()
            assert identity(observed['pid']) is not None, 'idle closed A backend'
        assert len({r['pid'] for r in self.wire('mode_at_prompt')}) == 1, 'A restarted between idle prompts'
        assert json.loads(config.read_text()) == {'level': 'ultrafast'}, 'restore overwrote startup default'

        # Explicitly quit A to release ownership. B's captured instance mode is
        # fast, while a new process's startup default remains A's ultrafast.
        a.quit()
        first = self.wire('start')[0]['pid']
        self.wait(lambda: identity(first) is None, 'explicit A quit did not release backend')
        self.wait(lambda: idle_screen(b.text) and '只读' not in b.text, 'B did not become writable')
        for n in range(2):
            b.submit(f'instance-b-{n}')
            self.wait(lambda n=n: len(self.wire('mode_at_prompt')) == 3+n, 'B sent after restoring Mode')
            observed = self.wire('mode_at_prompt')[-1]
            assert observed['level'] == 'fast', observed
            assert observed['pid'] != first, 'B reused exited A process'
            self.control(observed['pid'], 'finish')
            b.idle()
            assert identity(observed['pid']) is not None, 'idle closed B backend'
        assert len({r['pid'] for r in self.wire('mode_at_prompt')[2:]}) == 1, 'B restarted between idle prompts'
        assert json.loads(config.read_text()) == {'level': 'ultrafast'}, 'restore overwrote startup default'
        assert not any('session.activity' in req['message'] for req in self.commands('prompt')), 'unexpected idle probe'
        Terminal(self, 'mode-d').visible('ultrafast x8')
        self.checkpoint('cold Mode display, resident per-instance modes, explicit release and next startup default')

    def run_thinking(self):
        owner = Terminal(self, 'thinking-owner', saved=False)
        owner.idle()
        owner.send(b'\x1b[Z')  # Shift+Tab before the first user message
        self.wait(lambda: self.commands('cycle_thinking_level'), 'changed thinking')
        owner.idle()
        assert len(self.wire('start')) == 1 and not self.commands('prompt')
        owner.submit('first-with-high')
        owner.visible('STREAM-first-with-high')
        start, = self.wire('start')
        actual, = self.wire('thinking_at_prompt')
        assert actual['pid'] == start['pid'] and actual['level'] == 'high', actual
        self.control(start['pid'], 'finish')
        owner.idle()
        self.pump(1.2)
        assert identity(start['pid']) is not None, 'idle closed the backend holding high thinking'
        owner.quit()
        self.checkpoint('thinking selected in an empty tab applies to the first prompt on the resident backend')

    def run_fresh(self):
        owner = Terminal(self, 'fresh-owner', saved=False)
        owner.idle()
        assert not self.wire('start'), 'blank tab eagerly started Pi'
        owner.submit('new-first')
        owner.visible('STREAM-new-first')
        self.wait(lambda: len(self.wire('start')) == 1, 'new session starts one writer')
        start = self.wire('start')[0]
        self.session = pathlib.Path(start['session'])
        assert self.session.exists(), 'first user message did not persist at the preselected path'
        before = self.session.read_bytes()
        viewer = Terminal(self, 'fresh-viewer')
        viewer.visible('只读')
        assert len(self.wire('start')) == 1, 'newly persisted session admitted a second writer'
        self.control(start['pid'], 'finish')
        for terminal in (owner, viewer):
            terminal.visible('RESULT-new-first')
            terminal.idle()
        self.pump(1.2)
        assert identity(start['pid']) is not None, 'idle closed the first fresh writer'
        viewer.visible('只读')
        assert len(self.wire('start')) == 1, 'idle allowed a second writer'
        owner.quit()
        self.wait(lambda: identity(start['pid']) is None, 'explicit owner exit did not stop backend')
        self.wait(lambda: idle_screen(viewer.text) and '只读' not in viewer.text,
                  'viewer did not become writable after explicit owner exit')
        assert self.session.read_bytes().startswith(before), 'session identity changed on first persistence'
        viewer.submit('new-second')
        viewer.visible('STREAM-new-second')
        self.wait(lambda: len(self.wire('start')) == 2, 'released session did not hand off for second run')
        second = self.wire('start')[-1]
        assert second['session'] == str(self.session), 'handoff changed the native history path'
        loaded = [r for r in self.wire('loaded') if r['pid'] == second['pid']]
        assert loaded and 'RESULT-new-first' in loaded[-1]['texts']
        self.control(second['pid'], 'finish')
        viewer.visible('RESULT-new-second')
        viewer.idle()
        self.pump(1.2)
        assert identity(second['pid']) is not None, 'idle closed the second fresh writer'
        assert [r['message'] for r in self.commands('prompt')] == ['new-first', 'new-second']
        viewer.quit()
        self.checkpoint('new session stays owned while idle; explicit owner exit releases its path for the next writer')

    def run(self):
        a, b = Terminal(self, 'A'), Terminal(self, 'B')
        for terminal in (a, b):
            terminal.visible('SAVED-SESSION')
            terminal.idle()
        self.pump(.4)
        assert not self.wire('start'), 'opening a session started Pi'
        assert not self.registry.exists(), 'read-only browsing created lock metadata'
        self.checkpoint('two independent TUIs browse history without starting Pi or acquiring a lock')

        a.send('draft-A')
        b.send('draft-B')
        assert 'draft-A' in a.editor and 'draft-B' not in a.editor, a.editor
        assert 'draft-B' in b.editor and 'draft-A' not in b.editor, b.editor
        a.submit()
        a.visible('STREAM-draft-A')
        self.wait(lambda: len(self.wire('start')) == 1, 'one backend for the first explicit write')
        first = self.wire('start')[0]['pid']
        b.visible('运行中 · 由其他实例占用')
        b.visible('只读')
        b.visible(f'PID {a.p.pid}')
        assert 'draft-B' in b.editor, 'read-only polling overwrote the local draft'
        assert 'STREAM-draft-A' not in b.text, 'independent viewer received a live stream'
        b.submit()
        self.pump(.3)
        assert len(self.commands('prompt')) == 1, 'read-only submit forwarded or queued a prompt'
        assert 'draft-B' in b.editor, 'read-only submit consumed the draft'
        self.checkpoint('busy session shows its holder, refuses foreign writes, and preserves independent drafts')

        self.control(first, 'finish')
        for terminal in (a, b):
            terminal.visible('RESULT-draft-A')
            terminal.idle()
        self.pump(1.5)
        assert identity(first) is not None, 'idle closed the first Pi backend'
        assert len(self.wire('start')) == 1, 'idle backend was restarted or stolen'
        b.visible('只读')
        assert 'draft-B' in b.editor
        assert len(self.commands('prompt')) == 1, 'idle transition automatically submitted a foreign draft'
        assert a.p.poll() is None and b.p.poll() is None
        assert re.search(r'✓ \d+ 轮', a.text), 'owner lost its completed working row while idle'
        self.checkpoint('idle keeps Pi resident; owner retains lock and exposed viewers remain read-only')

        # Explicitly closing the last tab exits A and releases the backend.
        a.quit()
        self.wait(lambda: identity(first) is None, 'explicit owner quit did not stop backend')
        self.wait(lambda: idle_screen(b.text) and '只读' not in b.text,
                  'viewer did not become writable after explicit owner exit')
        assert 'draft-B' in b.editor, 'ownership handoff consumed the waiting draft'
        b.submit()
        b.visible('STREAM-draft-B')
        self.wait(lambda: len(self.wire('start')) == 2 and len(self.commands('prompt')) == 2,
                  'explicit release did not hand off to a new writer')
        second = self.wire('start')[-1]['pid']
        assert second != first
        loaded = [r for r in self.wire('loaded') if r['pid'] == second]
        assert loaded and 'RESULT-draft-A' in loaded[-1]['texts'], 'handoff reused stale in-memory history'

        c = Terminal(self, 'C')
        c.visible('RESULT-draft-A')
        c.visible('只读')
        c.submit()
        self.pump(.3)
        assert len(self.commands('prompt')) == 2, 'read-only observer admitted a foreign prompt'

        os.kill(b.p.pid, signal.SIGSTOP)
        self.pump(2.3)
        c.submit()
        assert len(self.wire('start')) == 2, 'SIGSTOP allowed a second writer'
        assert len(self.commands('prompt')) == 2, 'SIGSTOP replayed or accepted a foreign prompt'
        os.kill(b.p.pid, signal.SIGCONT)
        self.checkpoint('fresh writer reloads current history; SIGSTOP never permits timeout takeover')

        self.event(second, id='question-1', method='select', title='OWNER-QUESTION', options=['Approve', 'Decline'])
        b.visible('OWNER-QUESTION')
        assert 'OWNER-QUESTION' not in c.text
        b.send(b'\r')
        self.wait(lambda: len(self.commands('extension_ui_response')) == 1, 'owner answers the question once')
        self.control(second, 'finish')
        b.visible('RESULT-draft-B')
        c.visible('RESULT-draft-B')
        for terminal in (b, c):
            terminal.idle()
        self.pump(1.5)
        assert identity(second) is not None, 'idle closed the second Pi backend'
        assert len(self.wire('start')) == 2
        assert c.working is None, 'observer showed completed working statistics for foreign writer'
        assert not re.search(r'空闲', c.editor), 'idle appeared in the observer working message'
        assert re.search(r'空闲', c.text), 'observer sidebar lost its idle status'
        assert re.search(r'✓ \d+ 轮', b.text), 'executing owner lost its own completion row'
        assert len(self.commands('prompt')) == 2 and c.editor.strip()
        self.checkpoint('late viewers read persisted history, questions stay owner-scoped, and the idle writer stays resident')

        # Continue in the same resident backend, then leave an orphaned writer
        # after killing its owning TUI. The surviving process must keep its lock.
        b.send('iorphan-turn')
        b.submit()
        b.visible('STREAM-orphan-turn')
        self.wait(lambda: len(self.commands('prompt')) == 3, 'orphan-turn prompt missing')
        assert len(self.wire('start')) == 2 and self.wire('start')[-1]['pid'] == second, 'idle backend restarted between runs'
        self.control(second, 'keep_alive_after_eof')
        self.wait(lambda: any(r['pid'] == second for r in self.wire('keep_alive')), 'fixture armed for parent death')
        claim_path, = (self.registry / 'claims').glob('*.json')
        old_token = json.loads(claim_path.read_text())['Token']
        lock_inodes = {path.name: (path.stat().st_dev, path.stat().st_ino)
                       for path in (self.registry / 'locks').glob('*.lock')}
        os.kill(b.p.pid, signal.SIGKILL)
        self.wait(lambda: b.p.poll() is not None, 'owning TUI killed')
        self.wait(lambda: any(r['pid'] == second for r in self.wire('orphan')), 'writer survives parent EOF')
        assert identity(second), 'orphan fixture did not stay alive'
        c.visible('只读')
        c.submit()
        self.pump(2.3)
        assert len(self.wire('start')) == 2 and len(self.commands('prompt')) == 3
        self.checkpoint('parent SIGKILL leaves its resident writer protected; another TUI cannot steal ownership')
        os.kill(second, signal.SIGKILL)
        self.wait(lambda: identity(second) is None, 'orphan fixture stopped')
        self.wait(lambda: idle_screen(c.text) and '只读' not in c.text,
                  'orphan exit did not restore writable UI')
        assert not claim_path.exists(), 'dead writer left a stale Claim after recovery'
        assert len(self.wire('start')) == 2, 'recovery automatically started a writer'
        assert len(self.commands('prompt')) == 3, 'interrupted operation or old draft was automatically replayed'
        assert lock_inodes == {path.name: (path.stat().st_dev, path.stat().st_ino)
                               for path in (self.registry / 'locks').glob('*.lock')}, 'recovery replaced a lock inode'
        self.checkpoint('orphan Pi exit automatically clears its stale Claim and restores idle without resending')

        c.send(b'\x03')
        c.send('recovery-C')
        d = Terminal(self, 'D')
        d.send('recovery-D')
        for terminal in (c, d):
            terminal.send(b'\x1b')
            terminal.visible('-- NORMAL --')
        # Both explicit submissions race before either viewer sees the new owner.
        os.write(c.master, b'W')
        os.write(d.master, b'W')
        self.wait(lambda: len(self.wire('start')) == 3 and len(self.commands('prompt')) == 4,
                  'two recovering TUIs admit exactly one new writer')
        third = self.wire('start')[-1]['pid']
        message = self.commands('prompt')[-1]['message']
        assert message in ('recovery-C', 'recovery-D'), message
        winner, loser = (c, d) if message == 'recovery-C' else (d, c)
        losing_draft = 'recovery-D' if loser is d else 'recovery-C'
        winner.visible('STREAM-' + message)
        loser.visible('只读')
        assert losing_draft in loser.editor, 'losing contender consumed its unsent draft'
        claim = json.loads(claim_path.read_text())
        assert claim['Token'] != old_token and claim['OwnerPID'] == winner.p.pid
        assert claim['LauncherPID'] == third, 'concurrent recovery damaged the new writer Claim'
        self.pump(1.2)
        assert len(self.wire('start')) == 3 and len(self.commands('prompt')) == 4
        assert json.loads(claim_path.read_text())['Token'] == claim['Token'], 'polling removed the winner Claim'
        self.control(third, 'finish')
        winner.visible('RESULT-' + message)
        loser.visible('RESULT-' + message)
        winner.idle()
        self.pump(1.5)
        assert identity(third) is not None, 'idle closed the recovery winner backend'
        assert len(self.commands('prompt')) == 4 and losing_draft in loser.editor
        assert lock_inodes == {path.name: (path.stat().st_dev, path.stat().st_ino)
                               for path in (self.registry / 'locks').glob('*.lock')}
        self.checkpoint('simultaneous recovery submissions admit one writer, preserve the loser draft and keep the new Claim safe')
        # Close the viewer while it is still read-only. Once the winner
        # exits, Ctrl+D in that preserved, editable draft is delete-forward.
        loser.visible('只读')
        loser.quit()
        assert identity(third) is not None, 'closing a viewer stopped the writer'
        winner.quit()
        assert [r['message'] for r in self.commands('prompt')] == ['draft-A', 'draft-B', 'orphan-turn', message]
        return self.results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=pathlib.Path)
    parser.add_argument('--keep', action='store_true')
    args = parser.parse_args()
    if not sys.platform.startswith('linux'):
        parser.error('Linux /proc, PTY and signals are required; cross-platform acceptance is separate')
    temporary = tempfile.TemporaryDirectory(prefix='goui-ownership-e2e-') if not args.keep else None
    root = pathlib.Path(temporary.name if temporary else tempfile.mkdtemp(prefix='goui-ownership-e2e-'))
    suite = None
    try:
        binary = args.binary.resolve() if args.binary else root / 'pik'
        if not args.binary:
            subprocess.run(['go', 'build', '-o', str(binary), './cmd/pik'], cwd=ROOT, check=True)
        checks = []
        for name, method in [('ownership', 'run'), ('fresh', 'run_fresh'), ('thinking', 'run_thinking'), ('mode', 'run_mode')]:
            folder = root / name
            folder.mkdir()
            suite = Suite(folder, binary)
            try:
                getattr(suite, method)()
                checks += suite.results
            finally:
                suite.cleanup()
                suite = None
        print(json.dumps({'result': 'passed', 'checks': checks, 'isolated_root': str(root)}, ensure_ascii=False))
    except Exception:
        print('FAILED; isolated diagnostics:', root, '(use --keep to retain)', file=sys.stderr)
        raise
    finally:
        if suite:
            suite.cleanup()
        if temporary:
            temporary.cleanup()


if __name__ == '__main__':
    main()
