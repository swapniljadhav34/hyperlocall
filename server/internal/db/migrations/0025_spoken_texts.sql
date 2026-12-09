-- S4: the seeded Hindi and Marathi lines in spoken words (everyday Hinglish / Marathi with common
-- English words), matching the customer app's bundled wording. Lines an admin already changed
-- (updated_by is not 'system') are left alone.
UPDATE texts SET hi = 'आज क्या चाहिए?', mr = 'आज काय हवंय?', updated_at = now()
    WHERE key = 'home.greeting' AND updated_by = 'system';
UPDATE texts SET hi = 'पेमेंट से पहले हर चार्ज दिखता है।', mr = 'पेमेंटआधी प्रत्येक चार्ज दिसतो.', updated_at = now()
    WHERE key = 'checkout.no_hidden_charges' AND updated_by = 'system';
UPDATE texts SET hi = 'आप शिकायत कर सकते हैं; 48 घंटे में हम जवाब देंगे।', mr = 'तुम्ही तक्रार करू शकता; 48 तासांत आम्ही उत्तर देऊ.', updated_at = now()
    WHERE key = 'support.grievance_note' AND updated_by = 'system';
