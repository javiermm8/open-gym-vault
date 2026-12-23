-- PATCH /users/me used to save these instead of leaving the fields empty
UPDATE users SET birthday = NULL WHERE birthday = '0001-01-01';
UPDATE users SET bio = NULL WHERE bio = '';
UPDATE users SET sex = NULL WHERE sex = '';
