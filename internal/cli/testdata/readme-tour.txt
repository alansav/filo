$ filo roots add ~
Root added   ~
  - hidden files skipped

Scan #1   9 files seen . under 0.1 s . ~
  - 9 new

Next: filo report

$ filo report
Register   9 files . 197 B . ~

Roots
  ~                                                             9 files . 197 B
    hidden files skipped
    last scan #1, 2026-12-06 09:30, whole root: 9 seen, new 9, changed 0, moved 0, missing 0, errors 0

Retention                                                  9 files and symlinks
  [!] 9 need a retention (no retention 9)
    Where most need one (to depth 2)
    files   size
        3   72 B   Documents/bills
        3   69 B   Downloads
        2   38 B   Documents/car
        1   18 B   Pictures/2024
    Next: filo export [DIR] -o FILE, then filo update FILE, or filo rules add --directory DIR --retention POLICY

Largest files                                                             top 9
    size
    28 B   Downloads/setup.exe
    27 B   Downloads/printer-driver.zip
    26 B   Documents/bills/2024-02-15 Acme Energy.pdf
    25 B   Documents/bills/2024-01-15 Acme Energy.pdf
    25 B   Documents/car/service history.pdf
    21 B   Documents/bills/Riverside Water.pdf
    18 B   Pictures/2024/beach.jpg
    14 B   Downloads/ticket.pdf
    13 B   Documents/car/insurance.pdf

Duplicates                                                                 none

Broken symlinks                                                            none

Unreadable files                                                           none

Recent events                                                              none

Register snapshots                                   1, latest 2026-12-06 09:30
    ~/.local/share/filo/filo.db.snapshots

$ filo info "Documents/bills/2024-01-15 Acme Energy.pdf"
2024-01-15 Acme Energy.pdf   [!] needs a retention . 25 B . ~/Documents/bills
  File
    path        ~/Documents/bills/2024-01-15 Acme Energy.pdf
    root        ~
    size        25 B
    modified    2026-12-01 18:45   unchanged since the last scan (2026-12-06)
    sha256      e82d23968766fa1167f302bb137d88df6a0df233b426fa4b4e688d31e88165eb
    first seen  2026-12-06 (scan #1)
  Retention
    status      [!] undated: no retention
    retention   none
  Tags   none

Next: filo file set FILE --retention R, --file-date DATE or --duplicates always|records (filo help file for more)

$ filo file set "Documents/bills/2024-01-15 Acme Energy.pdf" --file-date 2024-01-15
Done   file_date 2024-01-15 . 1 file changed . ~
    file_date           until
    was    now          was    now
    none   2024-01-15   none   none
      Documents/bills/2024-01-15 Acme Energy.pdf

$ filo file set "Documents/bills/2024-01-15 Acme Energy.pdf" --retention 7y
Done   retention 7y . 1 file changed . ~
    retention    until
    was    now   was    now
    none   7y    none   2031-01-15   Documents/bills/2024-01-15 Acme Energy.pdf

$ filo file set "Documents/bills/2024-02-15 Acme Energy.pdf" --file-date 2024-02-15 --retention 7y
Done   file_date 2024-02-15 . retention 7y . 1 file changed . ~
    file_date           retention    until
    was    now          was    now   was    now
    none   2024-02-15   none   7y    none   2031-02-15
      Documents/bills/2024-02-15 Acme Energy.pdf

$ filo tag Documents/bills/*Acme* type:bill "sender:Acme Energy" year:2024
Tagged   2 files . type:bill . sender:Acme Energy . year:2024 . ~

    Documents/bills/2024-01-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024
    Documents/bills/2024-02-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024

$ filo tag Documents/car/insurance.pdf urgent
Tagged   1 file . urgent . ~

    Documents/car/insurance.pdf   urgent

$ filo find --tag type:bill
Scan #2   9 files seen . under 0.1 s . ~
  [ok] no changes

Found   2 files . 51 B . tagged type:bill . ~

    modified     size
    2026-12-01   25 B
      Documents/bills/2024-01-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024
    2026-12-01   26 B
      Documents/bills/2024-02-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024

$ filo retention add bills 7y
Added   bills . 7y

$ filo file set Documents/bills/*Acme* --retention bills
Set   retention bills . 2 files . ~

[!] 2 files have values that would be replaced:
    retention          until
    was   now          was          now
    7y    bills (7y)   2031-01-15   2031-01-15
      Documents/bills/2024-01-15 Acme Energy.pdf
    7y    bills (7y)   2031-02-15   2031-02-15
      Documents/bills/2024-02-15 Acme Energy.pdf

Replace the values of 2 files? [y/N/l] 

Done   retention bills . 2 files changed

$ filo retention set bills 10y
Done   bills is 10y . 2 files updated

$ filo triggers add car-sold --description "when the sale of the car is confirmed"
Added   car-sold . waiting . review every 3m . next on 2027-03-06

$ filo file set Documents/car/*.pdf --trigger "1y after car-sold"
Done   trigger 1y after car-sold . 2 files changed . ~
    trigger                    until
    was    now                 was    now
    none   1y after car-sold   none   after car-sold
      Documents/car/insurance.pdf
    none   1y after car-sold   none   after car-sold
      Documents/car/service history.pdf

$ filo triggers set car-sold --fired 2026-12-01
Fire car-sold   on 2026-12-01 . 2 files . ~

- 2 files would end sooner:
    trigger             was              until
    1y after car-sold   after car-sold   2027-12-01
      Documents/car/insurance.pdf
    1y after car-sold   after car-sold   2027-12-01
      Documents/car/service history.pdf

Fire car-sold on 2026-12-01, for 2 files? [y/N] 
Done   car-sold fired on 2026-12-01 . 2 files with a new date

$ filo export ~/Downloads -o ~/downloads.csv
Scan #3   3 files seen . under 0.1 s . ~, under Downloads/
  [ok] no changes

Export #1   3 files . ~, under Downloads/

  - 3 without a retention, 0 with one
  - 0 tagged, 3 without a tag

Next: fill in retention (7y, 18m, forever or a date) and tags (key:value or a bare value, separated by ;), or correct a name or a directory, then filo update /home/you/downloads.csv

$ filo update ~/downloads.csv
Update   downloads.csv . export #1 . 3 rows . ~

  [ok] 3 files given a retention
  [ok] 1 file had its tags changed

    Downloads/ticket.pdf   added type:ticket; trip:Lisbon

[!] 2 files are now past their retention. Check for a typo, such as 7d for 7y:
    retention    until
    2026-11-30   2026-11-30   Downloads/printer-driver.zip
    2026-11-30   2026-11-30   Downloads/setup.exe

Nothing has been deleted. Next: filo dispose

$ filo dispose
Ready to delete   2 files . 55 B . ~

Past their retention                                             2 files . 55 B
    until        size
    2026-11-30   27 B   Downloads/printer-driver.zip
    2026-11-30   28 B   Downloads/setup.exe

Delete all 2, select one by one, list them all, or none? [a/s/l/N] 
Done   deleted 2 files . freed 55 B

$ filo indexes add ~/Documents
Index added   Documents/index.html . 5 files . 4 tags . 14 pages . ~
  - its pages are in Documents/.index/; scans skip both
  - 2 files have no tags: they are listed on the page "no tags"

Next: open ~/Documents/index.html in a browser

