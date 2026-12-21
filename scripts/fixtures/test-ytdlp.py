#!/usr/bin/env python3
"""Check the synthetic extractor honors yt-dlp's metadata/playlist boundary."""
import json
from pathlib import Path
import subprocess
import sys
import unittest


class MetadataProtocolTest(unittest.TestCase):
    def metadata(self, *arguments):
        result = subprocess.run(
            [sys.executable, str(Path(__file__).with_name('yt-dlp.py')),
             '--dump-single-json', *arguments, '--',
             'https://www.youtube.com/watch?v=fixture-identity&list=fixture'],
            check=True, capture_output=True, text=True)
        return json.loads(result.stdout)

    def test_item_metadata_ignores_playlist_query_when_requested(self):
        item = self.metadata('--no-playlist')
        self.assertEqual(item.get('id'), 'fixture-identity')
        self.assertNotIn('entries', item)

    def test_playlist_discovery_still_returns_entries(self):
        playlist = self.metadata('--flat-playlist')
        self.assertEqual(playlist['_type'], 'playlist')
        self.assertEqual([item['id'] for item in playlist['entries']],
                         ['fixture-identity', 'fixture-second'])


if __name__ == '__main__':
    unittest.main()
