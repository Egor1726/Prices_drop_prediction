-- Extra endpoints used by the price collector / training data.
-- MOW is the Aviasales *city* code for "all Moscow airports" (training data uses LED-MOW, MOW-AER).
-- Applied automatically once (schema_migrations) when the backend image is rebuilt and restarted.
INSERT INTO airports (iata_code, name, city_code, country_code, time_zone, lat, lon) VALUES
    ('MOW', 'Moscow (all airports)', 'MOW', 'RU', 'Europe/Moscow', 55.7558, 37.6173),
    ('STW', 'Stavropol Shpakovskoye Airport', 'STW', 'RU', 'Europe/Moscow', 45.1092, 42.1128),
    ('ABA', 'Abakan Airport', 'ABA', 'RU', 'Asia/Krasnoyarsk', 53.7400, 91.3850),
    ('IJK', 'Izhevsk Airport', 'IJK', 'RU', 'Europe/Samara', 56.8281, 53.4575)
ON CONFLICT (iata_code) DO NOTHING;
