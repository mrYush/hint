"""Exercise the audit with synthetic attestations and no private trial data."""

import unittest
from unittest.mock import patch

from extract import BUFFERED_RELAY, CARD, GRADER, IMAGE, STREAMING_RELAY, check_card_controls


class CardControlsTest(unittest.TestCase):
    def setUp(self):
        self.result = {"trial": "sample", "variant": "D", "timeout": 3600, "replay": True}
        self.agent = {
            "trial": "sample", "name": "container", "id": IMAGE, "network": "none",
            "interfaces": ["lo"], "cpu": 2_000_000_000, "memory": 4_294_967_296,
            "relay": STREAMING_RELAY, "streaming": True,
        }
        self.verifier = {
            "container": "container", "task": CARD, "image_id": IMAGE,
            "agent_network": "none", "verifier_network": "none",
            "test_archive_sha256": GRADER, "timeout_sec": 3600,
        }

    def test_historical_relays(self):
        check_card_controls("28", self.result, self.agent, self.verifier)
        del self.agent["streaming"]
        check_card_controls("27", self.result, self.agent, self.verifier)
        with self.assertRaisesRegex(ValueError, "streaming"):
            check_card_controls("28", self.result, self.agent, self.verifier)
        self.agent["relay"] = BUFFERED_RELAY
        with self.assertRaisesRegex(ValueError, "relay"):
            check_card_controls("27", self.result, self.agent, self.verifier)
        for arm in "ACE":
            result = dict(self.result, variant=arm, replay=arm == "E")
            check_card_controls("24", result, self.agent, self.verifier)
            with self.assertRaisesRegex(ValueError, "relay"):
                check_card_controls("24", result, dict(self.agent, relay=STREAMING_RELAY), self.verifier)

    def test_changed_controls(self):
        for record, field, value in (
            (self.agent, "relay", BUFFERED_RELAY),
            (self.agent, "streaming", False),
            (self.agent, "cpu", 1_000_000_000),
            (self.agent, "memory", 2_147_483_648),
            (self.agent, "network", "bridge"),
            (self.verifier, "test_archive_sha256", "0" * 64),
            (self.verifier, "image_id", "other"),
            (self.verifier, "container", "other"),
            (self.verifier, "verifier_network", "bridge"),
            (self.result, "replay", False),
            (self.result, "timeout", 900),
        ):
            with self.subTest(field=field), patch.dict(record, {field: value}):
                with self.assertRaisesRegex(ValueError, field):
                    check_card_controls("28", self.result, self.agent, self.verifier)
