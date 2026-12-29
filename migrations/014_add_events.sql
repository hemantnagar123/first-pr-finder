-- Who took part in which open-source event. Google Summer of Code lists whole
-- organisations, and LFX Mentorship lists projects.
CREATE TABLE event_members (
    event TEXT NOT NULL CHECK (event IN ('gsoc', 'lfx')),
    name  TEXT NOT NULL, -- lower case: 'apache' is all its projects, 'helm/helm' only one
    year  INT  NOT NULL,
    PRIMARY KEY (event, name, year)
);
