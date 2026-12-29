#!/usr/bin/env python3
"""Probe the staged SMTP endpoint without issuing DATA or sending mail."""

import argparse
import json
import smtplib
import socket
import ssl
import sys

HOST = "hostingmail.minhtech.com.vn"
IP = "150.95.105.71"
RECIPIENTS = (f"root@{HOST}", f"postmaster@{HOST}", "root@localhost", "probe@example.net")


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def check_dns():
    addresses = {row[4][0] for row in socket.getaddrinfo(HOST, 25, socket.AF_INET, socket.SOCK_STREAM)}
    require(addresses == {IP}, f"Expected only A={IP}; got {sorted(addresses)}")
    ptr = socket.gethostbyaddr(IP)[0].rstrip(".").lower()
    require(ptr == HOST, f"Expected PTR={HOST}; got {ptr}")
    return {"A": sorted(addresses), "PTR": ptr, "resolver": "system"}


def ehlo(client, tls):
    code, _ = client.ehlo("staged-verifier.invalid")
    require(code == 250, f"EHLO failed: {code}")
    require(not client.has_extn("auth"), f"AUTH advertised ({'TLS' if tls else 'plaintext'})")
    if not tls:
        require(client.has_extn("starttls"), "STARTTLS missing")
    return sorted(client.esmtp_features)


def reject_recipients(client):
    results = []
    # One envelope per recipient avoids relying on server state after rejection.
    for sender in ("probe@example.org", ""):
        for recipient in RECIPIENTS:
            code, reply = client.mail(sender)
            require(code == 250, f"MAIL FROM rejected before RCPT: {code} {reply!r}")
            code, reply = client.rcpt(recipient)
            require(code == 554 and reply.split(None, 1)[:1] == [b"5.7.1"],
                    f"Expected RCPT 554 5.7.1 for {recipient}; got {code} {reply!r}")
            results.append({"sender": sender or "<>", "recipient": recipient, "code": code,
                            "reply": reply.decode("ascii", "replace")})
            code, _ = client.rset()
            require(code == 250, f"RSET failed: {code}")
    return results


def probe(address, timeout):
    # Connect to the pinned IP, but retain the authorized DNS name for SNI and PKIX.
    with smtplib.SMTP(timeout=timeout) as client:
        client._host = HOST
        code, banner = client.connect(address, 25)
        require(code == 220 and HOST.encode() in banner, f"Unexpected banner: {code} {banner!r}")
        features_before = ehlo(client, False)
        before = reject_recipients(client)
        code, reply = client.starttls(context=ssl.create_default_context())
        require(code == 220, f"STARTTLS failed: {code} {reply!r}")
        require(client.sock.version() in ("TLSv1.2", "TLSv1.3"), "TLS older than 1.2")
        features_after = ehlo(client, True)
        after = reject_recipients(client)
        return {"address": address, "port": 25, "tls_name": HOST, "tls": client.sock.version(),
                "cipher": client.sock.cipher()[0], "certificate_expires": client.sock.getpeercert()["notAfter"],
                "features_plaintext": features_before, "features_tls": features_after,
                "rcpt_plaintext": before, "rcpt_tls": after}


def closed_submission(address, timeout):
    results = {}
    for port in (465, 587):
        try:
            connection = socket.create_connection((address, port), timeout=timeout)
        except ConnectionRefusedError:
            results[str(port)] = "connection refused"
        except (TimeoutError, OSError) as exc:
            # Filtering cannot prove that a listener is absent.
            raise RuntimeError(f"Cannot prove {address}:{port} closed: {exc}") from exc
        else:
            connection.close()
            raise RuntimeError(f"Unexpected submission listener: {address}:{port}")
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--loopback", action="store_true", help="Also probe 127.0.0.1; run on the server only")
    parser.add_argument("--timeout", type=float, default=10, help="Per-operation socket timeout in seconds")
    args = parser.parse_args()
    if not 0 < args.timeout < float("inf"):
        parser.error("--timeout must be finite and positive")
    socket.setdefaulttimeout(args.timeout)
    report = {"scope": "staged SMTP only; no mailboxes, relay or deliverability claim; no DATA issued",
              "hostname": HOST, "public_ip": IP, "passed": False, "endpoints": []}
    try:
        report["dns"] = check_dns()
        for address in ([IP, "127.0.0.1"] if args.loopback else [IP]):
            result = probe(address, args.timeout)
            report["endpoints"].append(result)
            result["submission_ports"] = closed_submission(address, args.timeout)
        report["passed"] = True
    except (OSError, smtplib.SMTPException, RuntimeError, ValueError) as exc:
        report["error"] = str(exc)
    print(json.dumps(report, indent=2))
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    sys.exit(main())
