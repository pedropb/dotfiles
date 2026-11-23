"""Publish only the gateway's two IPv4 records. Never replace an existing address."""
import ipaddress
import json
import pathlib
import re
import subprocess
import urllib.error
import urllib.parse
import urllib.request


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def main():
    cfg = json.loads((pathlib.Path.home() / '.config/ultimate/gateway.json').read_text())
    domain = cfg['domain']
    if not re.fullmatch(r'(?:[a-z0-9-]+\.)+[a-z0-9-]+', domain):
        raise SystemExit('Invalid gateway name')
    ip = ipaddress.ip_address(subprocess.check_output(['tailscale', 'ip', '-4'], text=True).strip())
    if ip not in ipaddress.ip_network('100.64.0.0/10'):
        raise SystemExit('Expected a Tailscale IPv4 address')
    token = subprocess.check_output(['/usr/bin/security', 'find-generic-password', '-l', cfg['keychainLabel'], '-w'], text=True).strip()
    opener = urllib.request.build_opener(NoRedirect)

    def api(path, **kwargs):
        req = urllib.request.Request('https://api.cloudflare.com/client/v4/' + path, headers={
            'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json',
        }, **kwargs)
        try:
            with opener.open(req, timeout=30) as response:
                result = json.load(response)
        except urllib.error.HTTPError as err:
            raise SystemExit(f'Cloudflare rejected {req.get_method()} {path}: HTTP {err.code}') from None
        if not result['success'] or result.get('result_info', {}).get('total_pages', 1) > 1:
            raise SystemExit('Unexpected Cloudflare response; no further changes')
        return result['result']

    zone = domain
    while '.' in zone:
        zones = api('zones?' + urllib.parse.urlencode({'name': zone, 'status': 'active'}))
        if len(zones) == 1 and zones[0]['name'] == zone:
            break
        zone = zone.partition('.')[2]
    else:
        raise SystemExit('No matching active Cloudflare zone')
    records = 'zones/' + zones[0]['id'] + '/dns_records'
    posts = []
    for name in [domain, '*.' + domain]:
        existing = api(records + '?' + urllib.parse.urlencode({'name.exact': name, 'per_page': 100}))
        addresses = [r for r in existing if r['type'] in ('A', 'AAAA', 'CNAME', 'NS', 'HTTPS', 'SVCB')]
        if not addresses:
            posts.append({'type': 'A', 'name': name, 'content': str(ip), 'proxied': False, 'ttl': 300})
        elif len(addresses) != 1 or not (addresses[0]['type'] == 'A' and addresses[0]['content'] == str(ip) and not addresses[0]['proxied']):
            raise SystemExit(f'{name} conflicts with an existing record; nothing changed')
    if posts:
        api(records + '/batch', method='POST', data=json.dumps({'posts': posts}).encode())
    print(f'{domain} and *.{domain}: DNS-only A {ip} ({len(posts)} created)')


if __name__ == '__main__':
    main()
