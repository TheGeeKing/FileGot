# Changelog

## [0.7.0](https://github.com/TheGeeKing/FileGot/compare/v0.6.0...v0.7.0) (2026-12-23)


### Features

* **cli:** add a headless filegot-cli ([#92](https://github.com/TheGeeKing/FileGot/issues/92)) ([849593d](https://github.com/TheGeeKing/FileGot/commit/849593db8e535ca0b4e3755c9edcfdcc4b9b8f45))
* **media:** add plex, kodi, emby and jellyfin template helpers ([#90](https://github.com/TheGeeKing/FileGot/issues/90)) ([768fc4a](https://github.com/TheGeeKing/FileGot/commit/768fc4a7a8b0f450af49cd3650c52e31a9f8eff6))
* **media:** match and name TV specials ([#89](https://github.com/TheGeeKing/FileGot/issues/89)) ([63d40e2](https://github.com/TheGeeKing/FileGot/commit/63d40e25b135ece108f43539114f53af9acaa2d1))
* **settings:** add named settings profiles ([#93](https://github.com/TheGeeKing/FileGot/issues/93)) ([28afa6f](https://github.com/TheGeeKing/FileGot/commit/28afa6f80532dc047d8c099ae753aff7d9e6b845))
* **tv:** add TVmaze as a selectable TV provider ([#91](https://github.com/TheGeeKing/FileGot/issues/91)) ([e2c85c6](https://github.com/TheGeeKing/FileGot/commit/e2c85c6054d5741de600c41515318d715d6d7786))


### Bug Fixes

* **import:** keep automatic pairing within the same show ([#75](https://github.com/TheGeeKing/FileGot/issues/75)) ([4059ed8](https://github.com/TheGeeKing/FileGot/commit/4059ed821d37bd5dd53da09c10195fc2b2dd6227)), refs [#61](https://github.com/TheGeeKing/FileGot/issues/61)
* **matcher:** keep choices made in Review when matching again ([#77](https://github.com/TheGeeKing/FileGot/issues/77)) ([c9e5dec](https://github.com/TheGeeKing/FileGot/commit/c9e5decca942c707eb4d0e42e1b469adf3cce253)), refs [#63](https://github.com/TheGeeKing/FileGot/issues/63)
* **matcher:** stop a folder title from overriding the filename's show ([#74](https://github.com/TheGeeKing/FileGot/issues/74)) ([9aeaca2](https://github.com/TheGeeKing/FileGot/commit/9aeaca223a14d6d7207c038681db79dd3c29ce9a)), refs [#60](https://github.com/TheGeeKing/FileGot/issues/60)
* **media:** follow a junction or symbolic link added as a folder ([#87](https://github.com/TheGeeKing/FileGot/issues/87)) ([206cc71](https://github.com/TheGeeKing/FileGot/commit/206cc719c74a40729aeb2474edd9a4a9c1c1c7ba))
* **mediainfo:** classify resolution from width and height ([#85](https://github.com/TheGeeKing/FileGot/issues/85)) ([21e371f](https://github.com/TheGeeKing/FileGot/commit/21e371f9a359f314edc826f8deda167a02341cfc))
* **media:** keep scanning when a subfolder cannot be read ([#86](https://github.com/TheGeeKing/FileGot/issues/86)) ([4d77ade](https://github.com/TheGeeKing/FileGot/commit/4d77ade4cd15e6523f931f99f7f294d567ad01a0))
* **media:** keep title words that are also release tags ([#78](https://github.com/TheGeeKing/FileGot/issues/78)) ([0af6255](https://github.com/TheGeeKing/FileGot/commit/0af625528553552d80abfbcc136ea87c8be6617d)), refs [#64](https://github.com/TheGeeKing/FileGot/issues/64)
* **media:** omit optional fragments with a missing technical value ([#82](https://github.com/TheGeeKing/FileGot/issues/82)) ([f823b3a](https://github.com/TheGeeKing/FileGot/commit/f823b3a4c943a5016bb53f22464dc0a305e0a315)), refs [#68](https://github.com/TheGeeKing/FileGot/issues/68)
* **media:** parse names starting with 1x02 or E05 as episodes ([#79](https://github.com/TheGeeKing/FileGot/issues/79)) ([3ef223d](https://github.com/TheGeeKing/FileGot/commit/3ef223d23ffe9c59a4178bd791df64b080d0fb0b)), refs [#65](https://github.com/TheGeeKing/FileGot/issues/65)
* **media:** render braced bindings like the same expression ([#81](https://github.com/TheGeeKing/FileGot/issues/81)) ([1b73e42](https://github.com/TheGeeKing/FileGot/commit/1b73e4210897c771a7b635bf3c6be50941775a45)), refs [#67](https://github.com/TheGeeKing/FileGot/issues/67)
* **ui:** ask for season and episode in manual TV search ([#80](https://github.com/TheGeeKing/FileGot/issues/80)) ([f4a10ac](https://github.com/TheGeeKing/FileGot/commit/f4a10ac836efcead3752dcc0061e21011940bca7)), refs [#66](https://github.com/TheGeeKing/FileGot/issues/66)
* **ui:** keep expected episodes usable with technical templates ([#83](https://github.com/TheGeeKing/FileGot/issues/83)) ([b6d2764](https://github.com/TheGeeKing/FileGot/commit/b6d27647086233ada6aa168a37242db2fc2b19cc)), refs [#69](https://github.com/TheGeeKing/FileGot/issues/69)
* **ui:** keep the list unchanged when a pairing change fails ([#88](https://github.com/TheGeeKing/FileGot/issues/88)) ([b365efc](https://github.com/TheGeeKing/FileGot/commit/b365efc3c051ffbd2731e16877508004a824760e))
* **ui:** restore a file's own episode number when unpairing ([#76](https://github.com/TheGeeKing/FileGot/issues/76)) ([f77747a](https://github.com/TheGeeKing/FileGot/commit/f77747a3a7f304bcc9a687148bbfa435d3faa659)), refs [#62](https://github.com/TheGeeKing/FileGot/issues/62)

## [0.6.0](https://github.com/TheGeeKing/FileGot/compare/v0.5.1...v0.6.0) (2026-12-14)


### Features

* **matcher:** resolve every episode of a multi-episode file ([cb8d154](https://github.com/TheGeeKing/FileGot/commit/cb8d1540ce06d5055ad96ccb7a2d715baf3bce21))
* **media:** generate library folder layouts ([706d1a4](https://github.com/TheGeeKing/FileGot/commit/706d1a4989ba2ab0865f8b76199417ee35c80812)), closes [#2](https://github.com/TheGeeKing/FileGot/issues/2)
* **media:** name files holding several episodes ([d5b04f9](https://github.com/TheGeeKing/FileGot/commit/d5b04f91fb0c02bec8e58f3858d90186d415cac1))
* **rename:** journal and set file dates ([f8389b8](https://github.com/TheGeeKing/FileGot/commit/f8389b8cb5ee1db6a17d545c5c569d6575c8d2cd)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **rename:** keep a history of batches that can be reverted per file ([5308bcd](https://github.com/TheGeeKing/FileGot/commit/5308bcdd4b24a9da68d3feb2951b444e7197c652)), closes [#24](https://github.com/TheGeeKing/FileGot/issues/24)
* **rename:** move files into library folders transactionally ([e391ade](https://github.com/TheGeeKing/FileGot/commit/e391ade8b8cba32379fee31eb229e91c2f278cd6)), closes [#2](https://github.com/TheGeeKing/FileGot/issues/2)
* **settings:** add a versioned JSON format for naming presets ([ed7b4bc](https://github.com/TheGeeKing/FileGot/commit/ed7b4bc1c9e5b85fd04a95b62a60f584afb12eef)), closes [#33](https://github.com/TheGeeKing/FileGot/issues/33)
* **settings:** add movie and tv library folders ([b5dd571](https://github.com/TheGeeKing/FileGot/commit/b5dd571f77dbd76005a434bf841db7102f1639e9)), closes [#2](https://github.com/TheGeeKing/FileGot/issues/2)
* **settings:** add opt-in file date settings ([e4963d5](https://github.com/TheGeeKing/FileGot/commit/e4963d549962f2397bcd31b3ff2bc6f771578a5d)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* support multi-episode video files ([4691f96](https://github.com/TheGeeKing/FileGot/commit/4691f9618b28fbbfebd000363e4c02588718d443)), closes [#1](https://github.com/TheGeeKing/FileGot/issues/1)
* **ui:** add an Organize action for library folders ([e8ef20f](https://github.com/TheGeeKing/FileGot/commit/e8ef20f152e2ff48aa0ce82ef82b26721f30c3c8)), closes [#2](https://github.com/TheGeeKing/FileGot/issues/2)
* **ui:** date renamed files from release or air dates ([7a52570](https://github.com/TheGeeKing/FileGot/commit/7a525708cc23a7e113a165919353c32e57a4e84b)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **ui:** import and export naming presets from settings ([14f4033](https://github.com/TheGeeKing/FileGot/commit/14f40337cbecc6f701d5e4f734f1ade46073dc3c)), closes [#33](https://github.com/TheGeeKing/FileGot/issues/33)
* **ui:** replace Undo Last with a History menu ([ccaef69](https://github.com/TheGeeKing/FileGot/commit/ccaef69f312f29822e81e65b9ce30c13a6aec45d)), closes [#24](https://github.com/TheGeeKing/FileGot/issues/24)
* **ui:** show the folders of organized files in the history ([6f6a8dd](https://github.com/TheGeeKing/FileGot/commit/6f6a8dd3cdac1aa04759cf6e4857c9f590594676))


### Bug Fixes

* **matcher:** combine overviews and credits of every episode ([b24cfef](https://github.com/TheGeeKing/FileGot/commit/b24cfef6ac41629367d67dadafafa73c0d4a00cb))
* **matcher:** keep the primary release date over a regional disc date ([2e8eae5](https://github.com/TheGeeKing/FileGot/commit/2e8eae51b7ec5bf9bc6935fb1ebd99c0f7741dfb)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **matcher:** require an episode number when resolving a series ([fc79a8d](https://github.com/TheGeeKing/FileGot/commit/fc79a8dc122a8bb312bc600babaebf14c541989c))
* **media:** keep dots before the year in library folders ([4434424](https://github.com/TheGeeKing/FileGot/commit/443442401d16542e0511f1dd72fe6e827006bdff))
* **media:** reject multi-episode names read as one episode ([e78e1b7](https://github.com/TheGeeKing/FileGot/commit/e78e1b73b55430f3d796315d62935229baaac82d))
* **rename:** date files again when an undo is recovered ([d427e3a](https://github.com/TheGeeKing/FileGot/commit/d427e3a40ed1c48288ace10e2ed4e5f55327cf9e)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **rename:** ignore missing creation times ([c5e4dc5](https://github.com/TheGeeKing/FileGot/commit/c5e4dc575c0448ef2555655f275eeacc1b0ec07f)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **rename:** keep a rollback recoverable when the journal cannot be saved ([bb576cd](https://github.com/TheGeeKing/FileGot/commit/bb576cde729c5594419cea2390071f1024155665))
* **rename:** keep folders that FileGot did not create ([c78e404](https://github.com/TheGeeKing/FileGot/commit/c78e404f4f7b44fbe7cec9e7be5cf9b398b55389))
* **rename:** keep the journal while a drive is unavailable ([c6801bc](https://github.com/TheGeeKing/FileGot/commit/c6801bc21a784d7a1f9ccdcffe0dd49f45e535ed))
* **rename:** name the journal file in every unreadable history error ([e86fd8f](https://github.com/TheGeeKing/FileGot/commit/e86fd8fec04746c60c244a79a74ef95b98b6ad6f))
* **rename:** never overwrite or move symbolic links ([70db5db](https://github.com/TheGeeKing/FileGot/commit/70db5db77ef5889ac3b73c7d09a25d7e3ff47c12))
* **rename:** never revert a file that another revert put in place ([13117a0](https://github.com/TheGeeKing/FileGot/commit/13117a0c6fea0cb30076f1530791ed27c50eb9ad))
* **rename:** report the creation date undo could not restore ([ebfc5b0](https://github.com/TheGeeKing/FileGot/commit/ebfc5b057e4bee741aaa78878d2e9f86ee4275f3)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)
* **rename:** say in the history which files cannot return to their folder ([ce3c5e6](https://github.com/TheGeeKing/FileGot/commit/ce3c5e653d3cf3d46063ea97e05da157eb847c8e))
* **settings:** check preset paths and JSON errors precisely ([c3bdf0b](https://github.com/TheGeeKing/FileGot/commit/c3bdf0bf34a5f68916736d1392daf3525880b611)), closes [#33](https://github.com/TheGeeKing/FileGot/issues/33)
* **ui:** clear the preset status before a new import or export ([daa1941](https://github.com/TheGeeKing/FileGot/commit/daa194169f719e60188132d7307189f3866c60fd)), closes [#33](https://github.com/TheGeeKing/FileGot/issues/33)
* **ui:** do not mark expected episodes as failed renames ([e025e2a](https://github.com/TheGeeKing/FileGot/commit/e025e2aa4b98a22e511ff60d9254464276f4dbbb))
* **ui:** do not organize files that are already in place ([b164186](https://github.com/TheGeeKing/FileGot/commit/b1641866aed6cb1b78b0d54ea80ae51dfd111b49))
* **ui:** never pair a multi-episode file with one expected episode ([07390fb](https://github.com/TheGeeKing/FileGot/commit/07390fbc026bddc21fb1c11d2fd7ddc5ecd7adce))
* **ui:** offer recovery before History and tell close batches apart ([621c910](https://github.com/TheGeeKing/FileGot/commit/621c9107ac149f2b350b7a03d4384b9a96fb60ab))
* **ui:** skip placeholder years when dating files ([7c37c2d](https://github.com/TheGeeKing/FileGot/commit/7c37c2df4a86169a5c36e4a0025ff0b272cff4b3)), closes [#32](https://github.com/TheGeeKing/FileGot/issues/32)

## [0.5.1](https://github.com/TheGeeKing/FileGot/compare/v0.5.0...v0.5.1) (2026-12-14)


### Bug Fixes

* **matcher:** keep different shows in one folder apart ([337a4f0](https://github.com/TheGeeKing/FileGot/commit/337a4f08d2e17787a8d5b670c07f666eea9b2ac8))
* **media:** accept imdb ids that start with a zero ([a4698fd](https://github.com/TheGeeKing/FileGot/commit/a4698fd57477edd6b9d71953569740d88eaaa043))
* **media:** drop empty brackets when a year is missing ([1fb28ab](https://github.com/TheGeeKing/FileGot/commit/1fb28ab3370863958ee7c59ab36f81d2278bcfc5))
* **mediainfo:** read durations as seconds ([4580798](https://github.com/TheGeeKing/FileGot/commit/458079808af8cdc0406c75f96e35b6ce3e23fb3c))
* **media:** parse episode numbers with four digits ([568d005](https://github.com/TheGeeKing/FileGot/commit/568d00527b0ec005429909fb44dc2537684655c7))
* **media:** read years that belong to a title ([e18c58e](https://github.com/TheGeeKing/FileGot/commit/e18c58ecd408815ced06c89b88132daebc035482))
* **media:** recognize S01E01-02 as several episodes ([377277a](https://github.com/TheGeeKing/FileGot/commit/377277ae963c5b0fd3442cbfafaeed26019ea7e3))
* **metadata:** skip the season when series info is off ([ce41d1c](https://github.com/TheGeeKing/FileGot/commit/ce41d1c26d20dd5bfda11fd92aa4163175211ebb))
* **rename:** apply changes that only differ in case ([d26a15d](https://github.com/TheGeeKing/FileGot/commit/d26a15d26121050667935f7e1ab2783f74d51b05))
* **rename:** keep an interrupted rename recoverable ([763608d](https://github.com/TheGeeKing/FileGot/commit/763608d748b3737ed59b8d7a642c55928488c48d))
* **rename:** restore the right files when a rename shifts names ([92b140b](https://github.com/TheGeeKing/FileGot/commit/92b140bbbd2903823328b0097d8593b8bbf1bca2))
* **ui:** apply saved naming settings to every matched row ([d2038a2](https://github.com/TheGeeKing/FileGot/commit/d2038a21c3c0a68bc27c95ff693fe5fa42260f18))
* **ui:** keep files added while an operation runs ([b151d69](https://github.com/TheGeeKing/FileGot/commit/b151d6996fac9e802a25da925e6e9fce14153431))
* **ui:** keep rows visible when a scrolled list shrinks ([#52](https://github.com/TheGeeKing/FileGot/issues/52)) ([8913567](https://github.com/TheGeeKing/FileGot/commit/8913567dae86f168e6c4b51a1a9a8d07190697f8))
* **ui:** keep the metadata of imported episodes ([3170f68](https://github.com/TheGeeKing/FileGot/commit/3170f685e847c42d57e06cbfb59152a8d3e33239))
* **ui:** trust an explicit season and episode when pairing ([344069b](https://github.com/TheGeeKing/FileGot/commit/344069b13014d04903bc64be619aa17ec2987e6f))

## [0.5.0](https://github.com/TheGeeKing/FileGot/compare/v0.4.0...v0.5.0) (2026-12-12)


### Features

* in-app updates from signed GitHub releases ([#49](https://github.com/TheGeeKing/FileGot/issues/49)) ([9a380d9](https://github.com/TheGeeKing/FileGot/commit/9a380d9b4055ec8d44af9b89e6b6e42bad70d61a))


### Bug Fixes

* **rename:** avoid hidden attribute on SMB shares ([d1ea7a3](https://github.com/TheGeeKing/FileGot/commit/d1ea7a3e9801ffad4e22cadcf2a34744fd8ad06b))

## [0.4.0](https://github.com/TheGeeKing/FileGot/compare/v0.3.1...v0.4.0) (2026-10-25)


### Features

* **ui:** add bulk episode alignment ([af6adfe](https://github.com/TheGeeKing/FileGot/commit/af6adfe06a61d575adcfb52f6828253e496df723))


### Bug Fixes

* **media:** recognize vof as a language tag ([95761d8](https://github.com/TheGeeKing/FileGot/commit/95761d859ee84ce345878d8f869f3b634534c5cf))

## [0.3.1](https://github.com/TheGeeKing/FileGot/compare/v0.3.0...v0.3.1) (2026-09-23)


### Bug Fixes

* **ui:** make episode pairing fixtures portable ([9098d46](https://github.com/TheGeeKing/FileGot/commit/9098d46167f551130f469acfa0f01c9dd5c7d4e2))

## [0.3.0](https://github.com/TheGeeKing/FileGot/compare/v0.2.0...v0.3.0) (2026-09-23)


### Features

* **episodes:** map show-wide numbers to canonical placement ([fc7944f](https://github.com/TheGeeKing/FileGot/commit/fc7944f175124e34690bb1b7c0c688c8c5cfa85d)), closes [#42](https://github.com/TheGeeKing/FileGot/issues/42)
* **ui:** add conservative episode pairing fallbacks ([433f9e7](https://github.com/TheGeeKing/FileGot/commit/433f9e7c9b6d35993454b0813c7540fd85047b33)), closes [#39](https://github.com/TheGeeKing/FileGot/issues/39)
* **ui:** streamline show import workflow ([cd98765](https://github.com/TheGeeKing/FileGot/commit/cd98765b63d72761feee14af30421f070375a90f)), closes [#43](https://github.com/TheGeeKing/FileGot/issues/43)

## [0.2.0](https://github.com/TheGeeKing/FileGot/compare/v0.1.2...v0.2.0) (2026-08-02)


### Features

* **metadata:** opt-in embedded metadata writing ([#26](https://github.com/TheGeeKing/FileGot/issues/26)) ([70ffd83](https://github.com/TheGeeKing/FileGot/commit/70ffd83d28f49513033a787458601437d382473a))

## [0.1.2](https://github.com/TheGeeKing/FileGot/compare/v0.1.1...v0.1.2) (2026-08-01)


### Bug Fixes

* **build:** drop manual Windows icon resources ([711b33c](https://github.com/TheGeeKing/FileGot/commit/711b33c3aa2762ad1c1c96d39a53ceb674a4ffcd))
