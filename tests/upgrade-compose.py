"""Run with a trusted local setup ZIP, its pinned SHA256 and expected release version."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[1]
NAME = 'fixture-switchboard-1'
HOST = 'hub.example.test'


def fixture(tool: str, args: list[str]) -> None:
    home = Path.home()
    case = os.environ['CASE']
    updated = (home / 'updated').exists()
    with (home / 'calls').open('a') as out:
        print(tool, *args, file=out)
    if tool == 'curl':
        assert args[-1] in ('http://127.0.0.1:9191/health', f'https://{HOST}/health')
        assert 'Host: ' + HOST in args
        print(503 if case == 'health' and updated else 403 if case == 'origin' else 204)
        return
    port = '9192' if updated and case == 'changed' else '9191'
    cid = 'new' if updated else 'old'
    labels = {'com.docker.compose.project': 'fixture', 'com.docker.compose.service': 'switchboard',
              'com.docker.compose.project.config_files': str(home / 'compose.yaml'),
              'com.docker.compose.config-hash': 'custom' if case == 'custom' else 'standard'}
    mounts = [{'Type': 'volume', 'Name': 'other' if case == 'mount' else 'fixture_switchboard',
               'Destination': '/data', 'RW': True}]
    ports = {'8787/tcp': [{'HostIp': '127.0.0.1', 'HostPort': port}]}
    entry = ['/bin/switchboard']
    if args == ['context', 'show']:
        print('other' if case == 'context' else 'default')
    elif args[:2] == ['context', 'inspect']:
        print('ssh://remote.invalid' if case == 'remote' else 'unix:///var/run/docker.sock')
    elif args[0] == 'ps':
        assert args[-1] == 'label=com.docker.compose.project=fixture'
        print('old\nextra' if case == 'extra' else cid)
    elif args[:3] == ['container', 'inspect', '--format']:
        assert args[-1] == NAME
        for value in (cid, 'sha256:previous', True, labels, entry, ['serve'], mounts, ports, {'fixture_default': {}}):
            print(json.dumps(value))
    elif args == ['container', 'inspect', cid]:
        print(json.dumps([{'Config': {'Labels': labels, 'Entrypoint': entry}, 'Mounts': mounts,
                           'HostConfig': {'PortBindings': ports}, 'State': {'Running': True}}]))
    elif args[:2] == ['volume', 'inspect']:
        assert args[-1] == 'fixture_switchboard'
        print('local')
    elif args[:3] == ['compose', '-p', 'fixture']:
        assert args[-3:] == ['config', '--hash', 'switchboard']
        print('switchboard standard')
    elif args == ['exec', cid, 'switchboard', 'version']:
        print(os.environ['VERSION'] if updated and case != 'version' else '0.3.0')
    elif args[:3] == ['image', 'save', '-o']:
        assert args[-1] == 'sha256:previous'
        Path(args[3]).write_text('image')
    elif args == ['exec', cid, 'switchboard', 'backup']:
        print('/data/backups/switchboard-123-456')
    elif args[:2] == ['cp', 'old:/data/backups/switchboard-123-456']:
        dest = Path(args[2])
        dest.mkdir()
        (dest / 'config.json').write_text('{}')
        if case != 'incomplete':
            (dest / 'hub.db').write_text('fixture')
    elif args[:4] == ['compose', '--project-name', 'fixture', '--file']:
        assert os.environ['SWITCHBOARD_PORT'] == '9191' and os.environ['SWITCHBOARD_BIND'] == '127.0.0.1'
        assert os.environ['COMPOSE_REMOVE_ORPHANS'] == '0'
        if args[5:] == ['config', '--format', 'json']:
            service = {'ports': [{'host_ip': '127.0.0.1', 'published': port, 'target': 8787}],
                       'volumes': [{'type': 'volume', 'source': 'switchboard', 'target': '/data'}]}
            print(json.dumps({'name': 'fixture', 'services': {'switchboard': service},
                              'volumes': {'switchboard': {'name': 'fixture_switchboard'}}}))
        elif args[5:] == ['exec', '-T', 'switchboard', 'switchboard', 'backup']:
            (home / 'installer-backup').touch()
        else:
            assert args[5:] == ['up', '-d', '--build', 'switchboard']
            assert (home / 'installer-backup').exists()
            assert (Path.cwd().parent / 'backup/hub.db').is_file()
            (home / 'updated').touch()
    else:
        raise AssertionError(args)


def test(zip_path: Path, digest: str, version: str) -> None:
    assert hashlib.sha256(zip_path.read_bytes()).hexdigest() == digest
    for case in ('checksum', 'override', 'context', 'remote', 'kit', 'extra', 'mount', 'source', 'missing', 'custom',
                 'origin', 'incomplete', 'version', 'changed', 'health', 'success'):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            for tool in ('docker', 'curl'):
                exe = home / tool
                exe.write_text(f'#!{sys.executable} -I\n' + Path(__file__).read_text())
                exe.chmod(0o700)
            for file in ('compose.yaml', 'Dockerfile', '.dockerignore'):
                (home / file).write_bytes((ROOT / file).read_bytes())
            if case == 'missing':
                (home / 'compose.yaml').unlink()
            if case == 'source':
                (home / 'compose.yaml').write_text('custom')
            (home / 'switchboard-setup.zip').symlink_to(zip_path)
            env = dict(HOME=tmp, PATH=tmp, PASEO_HOME=tmp + '/paseo', SWITCHBOARD_DATA=tmp + '/data',
                       CASE=case, VERSION=version)
            if case == 'override':
                env['DOCKER_HOST'] = 'ssh://remote.invalid'
            helper = home / 'upgrade-compose.py'
            helper.write_bytes((ROOT / 'scripts/upgrade-compose.py').read_bytes())
            (home / 'sha256sum').symlink_to('/usr/bin/sha256sum')
            (home / 'python3').symlink_to(sys.executable)
            command = '''printf '%s  upgrade-compose.py\\n' "$1" | sha256sum -c - && python3 -I upgrade-compose.py "$2" "$3" fixture hub.example.test'''
            args = ['/bin/sh', '-c', command, 'upgrade', hashlib.sha256(helper.read_bytes()).hexdigest(),
                    '9.9.9' if case == 'kit' else version, '0' * 64 if case == 'checksum' else digest]
            result = subprocess.run(args, cwd=tmp, env=env, capture_output=True, text=True, timeout=20)
            calls = (home / 'calls').read_text() if (home / 'calls').exists() else ''
            assert (result.returncode == 0) == (case == 'success'), (case, result.stdout, result.stderr)
            upgraded = case in ('version', 'changed', 'health', 'success')
            assert (home / 'updated').exists() == upgraded, (case, result.stderr)
            if case == 'missing':
                assert 'recover the verified original release' in result.stderr
            if upgraded:
                for target in ('linux-arm64', 'linux-amd64'):
                    exe = next(home.glob(f'switchboard-*/switchboard/dist/{target}/switchboard'))
                    assert exe.stat().st_mode & 0o777 == 0o755
                assert next(home.glob('switchboard-*/previous-image.tar')).read_text() == 'image'
                assert next(home.glob('switchboard-*/backup/hub.db')).read_text() == 'fixture'
            elif case != 'incomplete':
                assert 'image save' not in calls and 'switchboard backup' not in calls
            if case in ('override', 'checksum'):
                assert not calls
            if case == 'success':
                assert calls.count('/health') == 4 and 'local and HTTPS health 204' in result.stdout
            print('PASS', case)


if Path(sys.argv[0]).name in ('docker', 'curl'):
    fixture(Path(sys.argv[0]).name, sys.argv[1:])
else:
    test(Path(sys.argv[1]).resolve(), sys.argv[2], sys.argv[3])
