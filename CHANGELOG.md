# Changelog

All notable changes to genai-otel-bridge. Generated from Conventional Commits.
## [8.0.11](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.10...v8.0.11) (2027-01-02)


### Bug Fixes

* **deps:** update go modules (non-major) ([#970](https://github.com/rknightion/genai-otel-bridge/issues/970)) ([28846dc](https://github.com/rknightion/genai-otel-bridge/commit/28846dc7efb97e7e5c0de421ca22ad9b9a38bc11))
* **deps:** update go modules (non-major) ([#971](https://github.com/rknightion/genai-otel-bridge/issues/971)) ([249328a](https://github.com/rknightion/genai-otel-bridge/commit/249328a98ef3616dc9dcf7d5c509bc8c9b25ba60))


### Performance

* **ci:** replace publish wait-for-ci polling with workflow_run trigger ([#966](https://github.com/rknightion/genai-otel-bridge/issues/966)) ([a8b55cd](https://github.com/rknightion/genai-otel-bridge/commit/a8b55cda73ebd6a47977db554a320a5f27759c45))


### Build & CI

* combine small PR checks via rknightion/.github v1.72.0 ([#972](https://github.com/rknightion/genai-otel-bridge/issues/972)) ([c31b16a](https://github.com/rknightion/genai-otel-bridge/commit/c31b16aabf1345dc9086964b1b8674f9ca49a90c))

## [8.0.10](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.9...v8.0.10) (2026-12-30)


### Build & CI

* finalise release candidates after the image, chart and notices ([#959](https://github.com/rknightion/genai-otel-bridge/issues/959)) ([1384a6e](https://github.com/rknightion/genai-otel-bridge/commit/1384a6e58ef213822df3b3c2ca4c4051c3991a90))

## [8.0.9](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.8...v8.0.9) (2026-12-29)


### Bug Fixes

* **deps:** update go modules (non-major) ([#950](https://github.com/rknightion/genai-otel-bridge/issues/950)) ([6c0a7cf](https://github.com/rknightion/genai-otel-bridge/commit/6c0a7cf5aca382e3b22e0e88bc59adc029a5fce5))


### Documentation

* distinguish edge and release CI waits in the publisher ([#952](https://github.com/rknightion/genai-otel-bridge/issues/952)) ([914958a](https://github.com/rknightion/genai-otel-bridge/commit/914958a20e5d709a33abb7c68713b80a6a74f37f))

## [8.0.8](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.7...v8.0.8) (2026-12-29)


### Bug Fixes

* **deps:** update go modules (non-major) ([#939](https://github.com/rknightion/genai-otel-bridge/issues/939)) ([ee98a04](https://github.com/rknightion/genai-otel-bridge/commit/ee98a045f3ee6cbc844984d84eeb686bf0eddfd3))


### Performance

* allocate coalescing state only when needed ([#948](https://github.com/rknightion/genai-otel-bridge/issues/948)) ([ef2727f](https://github.com/rknightion/genai-otel-bridge/commit/ef2727feed248fd49b83bfca38ebfad595fec620))


### Build & CI

* give release pushes their own concurrency group ([#947](https://github.com/rknightion/genai-otel-bridge/issues/947)) ([84f045b](https://github.com/rknightion/genai-otel-bridge/commit/84f045b96cf679dcfe5b83be8934ca9f16487c57))
* skip suites on main when the pull request tested the same tree ([#944](https://github.com/rknightion/genai-otel-bridge/issues/944)) ([7066dd3](https://github.com/rknightion/genai-otel-bridge/commit/7066dd321745a85c3e7d50bb4b57b00ad8cbf8eb))
* trigger edge publish via workflow_run and scope push security scans ([#945](https://github.com/rknightion/genai-otel-bridge/issues/945)) ([0f653a2](https://github.com/rknightion/genai-otel-bridge/commit/0f653a24c1d92db00b615821e8842a51c8a6bff6))

## [8.0.7](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.6...v8.0.7) (2026-12-27)


### Documentation

* link the Helm setup prerequisites ([#925](https://github.com/rknightion/genai-otel-bridge/issues/925)) ([1d88159](https://github.com/rknightion/genai-otel-bridge/commit/1d88159db55bd7d1095e87263394e440b664d0e6))

## [8.0.6](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.5...v8.0.6) (2026-12-27)


### Build & CI

* **release:** dispatch release-please after auto-merge ([#916](https://github.com/rknightion/genai-otel-bridge/issues/916)) ([24779a4](https://github.com/rknightion/genai-otel-bridge/commit/24779a4ee3adc6421cfbaf375156b9235f2486e5))

## [8.0.5](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.4...v8.0.5) (2026-12-27)


### Performance

* **otlp:** pool gzip writers and deduplicate helmgen value rendering ([#911](https://github.com/rknightion/genai-otel-bridge/issues/911)) ([924f663](https://github.com/rknightion/genai-otel-bridge/commit/924f663e139fb39b4be78ea1d31c1b24528e85ca))

## [8.0.4](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.3...v8.0.4) (2026-12-27)


### Documentation

* refresh documentation for changes since a7124c8c28f4 ([#901](https://github.com/rknightion/genai-otel-bridge/issues/901)) ([0f6346b](https://github.com/rknightion/genai-otel-bridge/commit/0f6346b33d794e3c21021d2b4418945fba3e32fc))


### Build & CI

* **semconv:** retry transient Weaver registry clone errors ([#907](https://github.com/rknightion/genai-otel-bridge/issues/907)) ([3b1fec7](https://github.com/rknightion/genai-otel-bridge/commit/3b1fec79aaf93f453110d0426b6573e47ba51356))

## [8.0.3](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.2...v8.0.3) (2026-12-26)


### Bug Fixes

* align validation prerequisites and staged file checks ([#883](https://github.com/rknightion/genai-otel-bridge/issues/883)) ([b173d05](https://github.com/rknightion/genai-otel-bridge/commit/b173d055c340ef605bd7c81222145fffacf81435))
* **cli:** reject stray arguments and document checkpoint recovery ([#880](https://github.com/rknightion/genai-otel-bridge/issues/880)) ([35a2ca5](https://github.com/rknightion/genai-otel-bridge/commit/35a2ca560054e9f2323f95117e667e9f13e341c6))
* **deps:** update module go.yaml.in/yaml/v3 to v4 ([#889](https://github.com/rknightion/genai-otel-bridge/issues/889)) ([4d9ccd8](https://github.com/rknightion/genai-otel-bridge/commit/4d9ccd869137d39fea33622308fcda26663f6828))
* **grafana:** remove deprecated LangSmith sum_5m recording rules and optimize OTLP labelKey allocations ([#898](https://github.com/rknightion/genai-otel-bridge/issues/898)) ([ebec921](https://github.com/rknightion/genai-otel-bridge/commit/ebec921839990aa464beb6e85f0a57e1d4f33091))
* **langsmith:** reject share tokens and signed URLs in run field lists ([#878](https://github.com/rknightion/genai-otel-bridge/issues/878)) ([1fe03df](https://github.com/rknightion/genai-otel-bridge/commit/1fe03dfbd560b71f8c7718d7fac60b85edba5503))
* name configuration fields consistently and update the YAML reader ([#887](https://github.com/rknightion/genai-otel-bridge/issues/887)) ([290ff20](https://github.com/rknightion/genai-otel-bridge/commit/290ff200eeb51b6e800502a0e99df5a077c4c65d))
* report bounded emission and checkpoint outcomes ([#885](https://github.com/rknightion/genai-otel-bridge/issues/885)) ([04f4689](https://github.com/rknightion/genai-otel-bridge/commit/04f4689ed2975b17ac5e16aec4e7434f5d91a519))


### Performance

* reuse OTLP label sort keys when entries tie ([#890](https://github.com/rknightion/genai-otel-bridge/issues/890)) ([3bf532a](https://github.com/rknightion/genai-otel-bridge/commit/3bf532a2e31e406823172ba3821d11c9dfcfc1f0))


### Documentation

* refresh documentation for changes since 1fe03dfbd560 ([#886](https://github.com/rknightion/genai-otel-bridge/issues/886)) ([7fa8d3a](https://github.com/rknightion/genai-otel-bridge/commit/7fa8d3ac604a915320b3f2a322d8abda6a4fc0d4))
* refresh documentation for changes since 7fa8d3ac604a ([#891](https://github.com/rknightion/genai-otel-bridge/issues/891)) ([a7124c8](https://github.com/rknightion/genai-otel-bridge/commit/a7124c8c28f4a68f765bd8da9f458d7923f20fb0))


### Build & CI

* gate release notices and serialise release requests ([#884](https://github.com/rknightion/genai-otel-bridge/issues/884)) ([2986111](https://github.com/rknightion/genai-otel-bridge/commit/2986111d3531442d6aafacb348132cbdf34919a8))

## [8.0.2](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.1...v8.0.2) (2026-12-24)


### Bug Fixes

* **governance:** block the singular completion key ([#872](https://github.com/rknightion/genai-otel-bridge/issues/872)) ([b3800d0](https://github.com/rknightion/genai-otel-bridge/commit/b3800d000c486e98c04e9b4e6c01f734d0b45739))

## [8.0.1](https://github.com/rknightion/genai-otel-bridge/compare/v8.0.0...v8.0.1) (2026-12-24)


### Bug Fixes

* **emit:** subtract rejected records on unsplit partial OTLP success ([#860](https://github.com/rknightion/genai-otel-bridge/issues/860)) ([ab1b0fd](https://github.com/rknightion/genai-otel-bridge/commit/ab1b0fd6e0389e0bccb8c1891585303efd0cb771))
* **portkey:** advise lowering settle when parked-window span is at or below settle ([#865](https://github.com/rknightion/genai-otel-bridge/issues/865)) ([103f1af](https://github.com/rknightion/genai-otel-bridge/commit/103f1aff4ef94d21f8dff12c20559df0fe15e219))
* **portkey:** reject short 200 Range fallback downloads ([#861](https://github.com/rknightion/genai-otel-bridge/issues/861)) ([fa35a67](https://github.com/rknightion/genai-otel-bridge/commit/fa35a674c26ce3722c27254a0132e74af8e9b664))
* **source:** reject completions and prompts in content checks ([#862](https://github.com/rknightion/genai-otel-bridge/issues/862)) ([a6438e5](https://github.com/rknightion/genai-otel-bridge/commit/a6438e5af5c8b97782179085a3825e111770f407))


### Documentation

* refresh documentation for changes since v8.0.0 ([#871](https://github.com/rknightion/genai-otel-bridge/issues/871)) ([2703f9f](https://github.com/rknightion/genai-otel-bridge/commit/2703f9f9707cdf06bdbc46a180a176156a82a6e1))
* **semconv:** align HTTP span registry notes and include shared collector attributes in semconv docs ([#863](https://github.com/rknightion/genai-otel-bridge/issues/863)) ([abcd418](https://github.com/rknightion/genai-otel-bridge/commit/abcd418937c65fe5a4d0181ed2144f946d51e59f))

## [8.0.0](https://github.com/rknightion/genai-otel-bridge/compare/v7.0.1...v8.0.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **langsmith:** reject runs settle at or above max_backfill ([#833](https://github.com/rknightion/genai-otel-bridge/issues/833))

### Bug Fixes

* **emit:** count split deliveries separately from checkpoint outcomes ([#848](https://github.com/rknightion/genai-otel-bridge/issues/848)) ([99316a7](https://github.com/rknightion/genai-otel-bridge/commit/99316a7b5d6295ce00d10dd14f3955a08cdec305))
* **langsmith:** reject runs settle at or above max_backfill ([#833](https://github.com/rknightion/genai-otel-bridge/issues/833)) ([7ca0720](https://github.com/rknightion/genai-otel-bridge/commit/7ca0720315ded2cdd77d47d6c6d95af23c590d6d))
* **langsmith:** report backfill skips after a successful query ([#846](https://github.com/rknightion/genai-otel-bridge/issues/846)) ([6128083](https://github.com/rknightion/genai-otel-bridge/commit/6128083db2267ceea83953cd2cf19c0f982b52da))
* **langsmith:** report stalled project paging as incomplete ([#847](https://github.com/rknightion/genai-otel-bridge/issues/847)) ([f2c0676](https://github.com/rknightion/genai-otel-bridge/commit/f2c06764f1e55579c512abbfa42199623a08b2b7))
* **portkey:** retry short resumed log downloads ([#845](https://github.com/rknightion/genai-otel-bridge/issues/845)) ([7932cef](https://github.com/rknightion/genai-otel-bridge/commit/7932ceff19a4df55bb8a14fbea83408f88159ba2))


### Refactor

* **emit:** centralise delivery outcomes ([#834](https://github.com/rknightion/genai-otel-bridge/issues/834)) ([fa20b61](https://github.com/rknightion/genai-otel-bridge/commit/fa20b61211442f767e1cd1ed1a2c7238ac4f807e))
* **langsmith:** share snapshot paging setting parsing ([#844](https://github.com/rknightion/genai-otel-bridge/issues/844)) ([96f086e](https://github.com/rknightion/genai-otel-bridge/commit/96f086eb26fb15af157a44d98ef0fff499008b52))
* **portkey:** centralise API requests ([#836](https://github.com/rknightion/genai-otel-bridge/issues/836)) ([f3a1f59](https://github.com/rknightion/genai-otel-bridge/commit/f3a1f593c15c7e3b3468f49bb917d18edb071afb))
* **selfobs:** generate metric catalogue and value sets ([#840](https://github.com/rknightion/genai-otel-bridge/issues/840)) ([7b4e174](https://github.com/rknightion/genai-otel-bridge/commit/7b4e174f328abb72224201d047e3e68e53dbc1c8))
* **source:** bind operational reporting to each loop ([#841](https://github.com/rknightion/genai-otel-bridge/issues/841)) ([a3bc11a](https://github.com/rknightion/genai-otel-bridge/commit/a3bc11a18fd2ab78fa1d9e7379a435b36ef9bed0))
* **source:** share log field helpers ([#839](https://github.com/rknightion/genai-otel-bridge/issues/839)) ([ff08815](https://github.com/rknightion/genai-otel-bridge/commit/ff088154617549f3c1b50b9e4a4b8ee7716bb49c))
* use standard sorted map keys for tenancy ([#843](https://github.com/rknightion/genai-otel-bridge/issues/843)) ([022a5d8](https://github.com/rknightion/genai-otel-bridge/commit/022a5d8b94edd77d8f4280c6dd5496da7ce15f65))


### Documentation

* refresh documentation for changes since a3bc11a18fd2 ([#851](https://github.com/rknightion/genai-otel-bridge/issues/851)) ([e395f89](https://github.com/rknightion/genai-otel-bridge/commit/e395f89b8c72d167f1acab37712c80ee75a48ea0))

## [7.0.1](https://github.com/rknightion/genai-otel-bridge/compare/v7.0.0...v7.0.1) (2026-12-23)


### Bug Fixes

* warn on unknown analytics settings and redact start-up errors ([#831](https://github.com/rknightion/genai-otel-bridge/issues/831)) ([6be81e6](https://github.com/rknightion/genai-otel-bridge/commit/6be81e6f508e51e386caaaa8a2a2a729ebc042d9))

## [7.0.0](https://github.com/rknightion/genai-otel-bridge/compare/v6.0.0...v7.0.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* take the shared exporter names from the Weaver registry ([#803](https://github.com/rknightion/genai-otel-bridge/issues/803))

### Features

* take the shared exporter names from the Weaver registry ([#803](https://github.com/rknightion/genai-otel-bridge/issues/803)) ([1c3f06a](https://github.com/rknightion/genai-otel-bridge/commit/1c3f06a2f98ff58f4be2b4b8f647b3eef0511118))


### Bug Fixes

* **deps:** update go modules (non-major) ([#744](https://github.com/rknightion/genai-otel-bridge/issues/744)) ([71d6759](https://github.com/rknightion/genai-otel-bridge/commit/71d6759dc123a67543952c0cf5ff352b4070e310))
* **deps:** update go modules (non-major) ([#746](https://github.com/rknightion/genai-otel-bridge/issues/746)) ([857ae3e](https://github.com/rknightion/genai-otel-bridge/commit/857ae3ed3e0055b66120047af56607e58ca9193d))
* **deps:** update go modules (non-major) ([#798](https://github.com/rknightion/genai-otel-bridge/issues/798)) ([9b4ba89](https://github.com/rknightion/genai-otel-bridge/commit/9b4ba892e737146eacfe223abf88ccb7c385eeda))
* **langsmith:** label a project with no name by its ID in the sessions loop ([#820](https://github.com/rknightion/genai-otel-bridge/issues/820)) ([05ada86](https://github.com/rknightion/genai-otel-bridge/commit/05ada868a83d0cbcd6743d22de5c67ad61040fd7))
* **portkey:** keep a parked log window with a saved position to one export job ([#823](https://github.com/rknightion/genai-otel-bridge/issues/823)) ([1735edc](https://github.com/rknightion/genai-otel-bridge/commit/1735edc29947c352891b1faed558575e95e31496))
* **portkey:** make one export job for an oversize first log window ([#817](https://github.com/rknightion/genai-otel-bridge/issues/817)) ([82a4f56](https://github.com/rknightion/genai-otel-bridge/commit/82a4f560bfa0b4ec820e50f5c047f48a7f7a6c19))
* **schedule:** report a refused checkpoint write when the reload fails ([#815](https://github.com/rknightion/genai-otel-bridge/issues/815)) ([0cc4edc](https://github.com/rknightion/genai-otel-bridge/commit/0cc4edc706554c7d34c322ea8ebd74c9d06c606c))


### Refactor

* **langsmith:** use one start-up path, request function and project pager ([#816](https://github.com/rknightion/genai-otel-bridge/issues/816)) ([6970aea](https://github.com/rknightion/genai-otel-bridge/commit/6970aea76d93c112d05538651fbbd3b1664ab823))


### Documentation

* give every page a kind and a reader, and check them in CI ([#822](https://github.com/rknightion/genai-otel-bridge/issues/822)) ([c728c48](https://github.com/rknightion/genai-otel-bridge/commit/c728c481635564bc8a6162657aad8156822356c6))
* optimise README and visuals for GitHub discoverability ([#758](https://github.com/rknightion/genai-otel-bridge/issues/758)) ([7ff57b6](https://github.com/rknightion/genai-otel-bridge/commit/7ff57b6311c3bb7cb508f9c90c3bcb4bcc6b5aa1))
* refresh documentation for changes since ca1e6edb451a ([#807](https://github.com/rknightion/genai-otel-bridge/issues/807)) ([e05df57](https://github.com/rknightion/genai-otel-bridge/commit/e05df57a88f1a963f9d267f9d8d586e55ad0e0dc))
* refresh documentation for changes since d67fff66bcd4 ([#764](https://github.com/rknightion/genai-otel-bridge/issues/764)) ([ca1e6ed](https://github.com/rknightion/genai-otel-bridge/commit/ca1e6edb451ab2849970e3ae35367279f7c64b15))
* refresh documentation for changes since da15d5bd751d ([#825](https://github.com/rknightion/genai-otel-bridge/issues/825)) ([86dcdea](https://github.com/rknightion/genai-otel-bridge/commit/86dcdea3e6bdef81ec641ff840994e18e1e99b36))
* refresh documentation for changes since e05df57a88f1 ([#821](https://github.com/rknightion/genai-otel-bridge/issues/821)) ([da15d5b](https://github.com/rknightion/genai-otel-bridge/commit/da15d5bd751d81134349f7ec7e1f2674c097982f))


### Build & CI

* give the test and race jobs their own Go build caches ([#795](https://github.com/rknightion/genai-otel-bridge/issues/795)) ([d0d5270](https://github.com/rknightion/genai-otel-bridge/commit/d0d527086c912c3b9a5aa6a0160d7bfdf8fc7964))
* run focused tests on a pushed ref ([#749](https://github.com/rknightion/genai-otel-bridge/issues/749)) ([f4a1545](https://github.com/rknightion/genai-otel-bridge/commit/f4a1545b5957e7b23f90c119af6ff0a337c36288))

## [6.0.0](https://github.com/rknightion/genai-otel-bridge/compare/v5.0.1...v6.0.0) (2026-12-17)


### ⚠ BREAKING CHANGES

* **portkey:** collect bounded metadata and isolate tenant logs ([#719](https://github.com/rknightion/genai-otel-bridge/issues/719))

### Features

* batch ConfigMap checkpoints and bound Portkey downloads ([#735](https://github.com/rknightion/genai-otel-bridge/issues/735)) ([4d1bd81](https://github.com/rknightion/genai-otel-bridge/commit/4d1bd8165739287e610e89e2a636e95de966f764))
* **config:** add typed Portkey settings and checked migration ([#720](https://github.com/rknightion/genai-otel-bridge/issues/720)) ([b66b58c](https://github.com/rknightion/genai-otel-bridge/commit/b66b58cf173d4f0d1da5061696226dacfc60f26f))
* **portkey:** collect bounded metadata and isolate tenant logs ([#719](https://github.com/rknightion/genai-otel-bridge/issues/719)) ([4329bb9](https://github.com/rknightion/genai-otel-bridge/commit/4329bb96c0cfe2e9f86a376f3a5fab899d33e147))


### Bug Fixes

* **deps:** update dependency pyyaml to v6.0.5 ([#703](https://github.com/rknightion/genai-otel-bridge/issues/703)) ([8236846](https://github.com/rknightion/genai-otel-bridge/commit/8236846d662aafba8fae2e0a9c2878a7f95e7e02))
* **deps:** update go modules (non-major) ([#701](https://github.com/rknightion/genai-otel-bridge/issues/701)) ([3d927ff](https://github.com/rknightion/genai-otel-bridge/commit/3d927ff68186935ca492afdbc7b7dbe95e765097))
* **deps:** update go modules (non-major) ([#713](https://github.com/rknightion/genai-otel-bridge/issues/713)) ([d8fe202](https://github.com/rknightion/genai-otel-bridge/commit/d8fe202eac24f8d0ee3b5534773c2c39136dce0c))
* **deps:** update kubernetes libraries to v0.38.0 ([#737](https://github.com/rknightion/genai-otel-bridge/issues/737)) ([1f943e4](https://github.com/rknightion/genai-otel-bridge/commit/1f943e4915718dbd777294703e5f203e6f821632))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.76.0 ([#702](https://github.com/rknightion/genai-otel-bridge/issues/702)) ([4e1f51f](https://github.com/rknightion/genai-otel-bridge/commit/4e1f51f7fc5b4d56cf6371ef2d5b036303d550be))
* **portkey:** accept single workspace filters on scoped log exports ([#728](https://github.com/rknightion/genai-otel-bridge/issues/728)) ([e5d303b](https://github.com/rknightion/genai-otel-bridge/commit/e5d303b987ed46ea1d8543fafe7c9017d1d78b56))
* **portkey:** request the metadata column for enabled selection modes ([#730](https://github.com/rknightion/genai-otel-bridge/issues/730)) ([a1719d5](https://github.com/rknightion/genai-otel-bridge/commit/a1719d58de517ef5fc0559a52ace279c0a032b83))


### Documentation

* keep project-specific checks and remove repeated instructions ([#710](https://github.com/rknightion/genai-otel-bridge/issues/710)) ([b208216](https://github.com/rknightion/genai-otel-bridge/commit/b208216d0730ef6986f47e88cf44dbdb6fc81d3b))
* link alert examples to their shipped definitions ([#697](https://github.com/rknightion/genai-otel-bridge/issues/697)) ([a41cb29](https://github.com/rknightion/genai-otel-bridge/commit/a41cb29839c60c5f47aafc8d98dd0d313e391f05))
* refresh documentation for changes since 2ba0676e6665 ([#732](https://github.com/rknightion/genai-otel-bridge/issues/732)) ([2e9d9e9](https://github.com/rknightion/genai-otel-bridge/commit/2e9d9e920b00352db09d7f0f7e3391fcea3c3916))
* refresh documentation for changes since 2e9d9e920b00 ([#736](https://github.com/rknightion/genai-otel-bridge/issues/736)) ([6006ede](https://github.com/rknightion/genai-otel-bridge/commit/6006ede706acd36f630d09e9804378248c3bea0e))
* refresh documentation for changes since 93054d402084 ([#724](https://github.com/rknightion/genai-otel-bridge/issues/724)) ([2ba0676](https://github.com/rknightion/genai-otel-bridge/commit/2ba0676e66651b4bf78ae64c0f4200819c9b4b8a))
* refresh documentation for changes since v5.0.1 ([#722](https://github.com/rknightion/genai-otel-bridge/issues/722)) ([93054d4](https://github.com/rknightion/genai-otel-bridge/commit/93054d4020844cc053788fbe9c940cd58c09a557))

## [5.0.1](https://github.com/rknightion/genai-otel-bridge/compare/v5.0.0...v5.0.1) (2026-12-10)


### Bug Fixes

* **coordinate/lease:** verify HolderIdentity before accepting LeaseTransitions in Coordinator.epoch ([#666](https://github.com/rknightion/genai-otel-bridge/issues/666)) ([fde85ed](https://github.com/rknightion/genai-otel-bridge/commit/fde85ede6fd9d229c7d5f86be015f3c7c7464e1c))
* **deps:** build with Go 1.27.5 for GO-2026-7052/7051/7038 ([#685](https://github.com/rknightion/genai-otel-bridge/issues/685)) ([1ea5363](https://github.com/rknightion/genai-otel-bridge/commit/1ea53639b12c9a855860bfd48745b3ce15948522))
* **deps:** update go modules (non-major) ([#593](https://github.com/rknightion/genai-otel-bridge/issues/593)) ([b002f1c](https://github.com/rknightion/genai-otel-bridge/commit/b002f1c43300ebbe7c987b62e80bfba8493ed917))
* **deps:** update go modules (non-major) ([#607](https://github.com/rknightion/genai-otel-bridge/issues/607)) ([196ca2e](https://github.com/rknightion/genai-otel-bridge/commit/196ca2edcddc67d84c35a445ad1aa6d69fc40b77))
* **deps:** update go modules (non-major) ([#610](https://github.com/rknightion/genai-otel-bridge/issues/610)) ([3e685d8](https://github.com/rknightion/genai-otel-bridge/commit/3e685d807b6d0877f53f0fb19e54c97518867fab))
* **deps:** update go modules (non-major) ([#650](https://github.com/rknightion/genai-otel-bridge/issues/650)) ([721a20e](https://github.com/rknightion/genai-otel-bridge/commit/721a20e0f40b7d060fa83a106aa8ab477f2b9ba6))
* **deps:** update go modules (non-major) ([#658](https://github.com/rknightion/genai-otel-bridge/issues/658)) ([7c07a72](https://github.com/rknightion/genai-otel-bridge/commit/7c07a726876163784f46bbab64405d43ee4c52c5))
* **deps:** update go modules (non-major) ([#670](https://github.com/rknightion/genai-otel-bridge/issues/670)) ([5512481](https://github.com/rknightion/genai-otel-bridge/commit/5512481ed6e8342aa1e0a97f132e60367643e432))
* **deps:** update go modules (non-major) ([#683](https://github.com/rknightion/genai-otel-bridge/issues/683)) ([011dff5](https://github.com/rknightion/genai-otel-bridge/commit/011dff5324339d75ddd940b9e2625e0420b2adae))
* **deps:** update kubernetes libraries to v0.37.4 ([#667](https://github.com/rknightion/genai-otel-bridge/issues/667)) ([82d7dc7](https://github.com/rknightion/genai-otel-bridge/commit/82d7dc79989842bb6ca22699638ab2251aa9b05e))
* **deps:** update module github.com/aws/aws-sdk-go-v2/config to v1.33.26 ([#619](https://github.com/rknightion/genai-otel-bridge/issues/619)) ([4d40021](https://github.com/rknightion/genai-otel-bridge/commit/4d40021feb94c71200c7a2ff8ca6026839a97c5d))
* **deps:** update module go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp to v0.73.0 ([#646](https://github.com/rknightion/genai-otel-bridge/issues/646)) ([97727f1](https://github.com/rknightion/genai-otel-bridge/commit/97727f10c8358311bc35e36420deca1d3d8875e4))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.12.0 ([#673](https://github.com/rknightion/genai-otel-bridge/issues/673)) ([223eab8](https://github.com/rknightion/genai-otel-bridge/commit/223eab8fc16f00339bf959b6d4fe0b60c1069be7))
* **deps:** update module k8s.io/client-go to v0.37.4 ([#668](https://github.com/rknightion/genai-otel-bridge/issues/668)) ([67cb357](https://github.com/rknightion/genai-otel-bridge/commit/67cb357a478e9f2a2ff280ba4ff92fee4a64fbbf))
* **deps:** update opentelemetry to v1.48.0 ([#634](https://github.com/rknightion/genai-otel-bridge/issues/634)) ([96b3f99](https://github.com/rknightion/genai-otel-bridge/commit/96b3f9983800c3a10451410615e82a79693ad080))
* **selfobs:** stop stamping service.version on self metrics ([#591](https://github.com/rknightion/genai-otel-bridge/issues/591)) ([84922b3](https://github.com/rknightion/genai-otel-bridge/commit/84922b33547579ae11de7a189d312f015564ac92))


### Documentation

* correct the multi-tenancy design heading levels ([#633](https://github.com/rknightion/genai-otel-bridge/issues/633)) ([edd333b](https://github.com/rknightion/genai-otel-bridge/commit/edd333bcb6d4a77a3d4f2319190f7d72064f5313))
* refresh documentation for changes since v5.0.0 ([#676](https://github.com/rknightion/genai-otel-bridge/issues/676)) ([6837770](https://github.com/rknightion/genai-otel-bridge/commit/68377703f95c9a3f60d0de80bc13c238822a792b))
* remove extra.js that broke mermaid diagrams ([#645](https://github.com/rknightion/genai-otel-bridge/issues/645)) ([bf56224](https://github.com/rknightion/genai-otel-bridge/commit/bf56224b485861d59e215b282d31fa28496190d4))


### Build & CI

* drop ready_for_review workflow trigger ([#635](https://github.com/rknightion/genai-otel-bridge/issues/635)) ([c24a9bb](https://github.com/rknightion/genai-otel-bridge/commit/c24a9bb3c859786c760b479d473e10150e846d75))
* gate the helper scripts with locked tools ([#625](https://github.com/rknightion/genai-otel-bridge/issues/625)) ([d5d065f](https://github.com/rknightion/genai-otel-bridge/commit/d5d065f9e177f93bfea4a26e7e4b780e6341dec4))
* migrate secret scanning to betterleaks and reusable workflow ([#642](https://github.com/rknightion/genai-otel-bridge/issues/642)) ([377d7f7](https://github.com/rknightion/genai-otel-bridge/commit/377d7f7bd05ee49a291641f1398b15c3fcb40726))
* overlap k3d cluster start-up with image builds in e2e ([#594](https://github.com/rknightion/genai-otel-bridge/issues/594)) ([99a8e22](https://github.com/rknightion/genai-otel-bridge/commit/99a8e22015dda4eb72ba265b4ab16d01ffd7ad1d))
* skip application suites on hub-pin, release and vend-sync pull requests ([#598](https://github.com/rknightion/genai-otel-bridge/issues/598)) ([1b93f03](https://github.com/rknightion/genai-otel-bridge/commit/1b93f03643189b051ea4099a286da067b661392a))
* trim repeated CI work (fleet CI review) ([#596](https://github.com/rknightion/genai-otel-bridge/issues/596)) ([c37bbe1](https://github.com/rknightion/genai-otel-bridge/commit/c37bbe1a4acafee18ed377ed1060858b8b6fa542))

## [5.0.0](https://github.com/rknightion/genai-otel-bridge/compare/v4.3.1...v5.0.0) (2026-11-27)


### ⚠ BREAKING CHANGES

* **chart:** keep config revisions across stopped rollouts ([#589](https://github.com/rknightion/genai-otel-bridge/issues/589))

### Bug Fixes

* **chart:** keep config revisions across stopped rollouts ([#589](https://github.com/rknightion/genai-otel-bridge/issues/589)) ([2c32a6a](https://github.com/rknightion/genai-otel-bridge/commit/2c32a6acd7ffc920ede0e04c7f2a488bff329993))
* **grafana:** use valid recording rule names and alert UIDs ([#588](https://github.com/rknightion/genai-otel-bridge/issues/588)) ([978f432](https://github.com/rknightion/genai-otel-bridge/commit/978f43236caa12bcd57a61f66e22e692c329e0f8))


### Documentation

* **portkey:** ship logs_export off in every example ([#586](https://github.com/rknightion/genai-otel-bridge/issues/586)) ([ffb8b17](https://github.com/rknightion/genai-otel-bridge/commit/ffb8b1788d1445edceec0814785a10306f47b7fd))

## [4.3.1](https://github.com/rknightion/genai-otel-bridge/compare/v4.3.0...v4.3.1) (2026-11-27)


### Bug Fixes

* **langsmith:** bound usage span-stat windows ([#582](https://github.com/rknightion/genai-otel-bridge/issues/582)) ([4465d4d](https://github.com/rknightion/genai-otel-bridge/commit/4465d4d224930e5f5c36f380c599c90f0b6979b0))

## [4.3.0](https://github.com/rknightion/genai-otel-bridge/compare/v4.2.0...v4.3.0) (2026-11-27)


### Features

* accept the tenant shape and prove delivery end to end on k3d ([#563](https://github.com/rknightion/genai-otel-bridge/issues/563)) ([84fcd2c](https://github.com/rknightion/genai-otel-bridge/commit/84fcd2c6321b87a517ec0ffe0ba89fe07237da0f))


### Bug Fixes

* check every tenant pipeline in offline config validation ([#574](https://github.com/rknightion/genai-otel-bridge/issues/574)) ([3a87221](https://github.com/rknightion/genai-otel-bridge/commit/3a87221d253db0733ce71b55563f0dc7721b58d7))
* pre-seed emit_errors_total and auth_errors_total so the first failure fires its alert ([#518](https://github.com/rknightion/genai-otel-bridge/issues/518)) ([2d8a6f8](https://github.com/rknightion/genai-otel-bridge/commit/2d8a6f81f5e36798d74016e7f35bf53782d60109))
* **schedule:** keep scope auth backoff when checkpoint loads fail ([#571](https://github.com/rknightion/genai-otel-bridge/issues/571)) ([7ba3613](https://github.com/rknightion/genai-otel-bridge/commit/7ba361395b7b48ef849be79dde5b76bf9058af0c))
* **selfobs:** attribute hook-fed counters to their source instance ([#577](https://github.com/rknightion/genai-otel-bridge/issues/577)) ([886e6f5](https://github.com/rknightion/genai-otel-bridge/commit/886e6f50348d789ff588efeabb8d9fc202ddc892))
* **selfobs:** count failed scope match writes ([#579](https://github.com/rknightion/genai-otel-bridge/issues/579)) ([b842257](https://github.com/rknightion/genai-otel-bridge/commit/b8422570bbc322fca94b2abc1847bb253cecb54c))
* stretch the wait for auth (401/403) failures like quota failures ([#540](https://github.com/rknightion/genai-otel-bridge/issues/540)) ([c062b1d](https://github.com/rknightion/genai-otel-bridge/commit/c062b1d251ab3e7c497245069e6a8b8fd8988f7e))


### Refactor

* add a vendor-neutral scope gate asked by the scheduler before each collect ([#548](https://github.com/rknightion/genai-otel-bridge/issues/548)) ([bd19f53](https://github.com/rknightion/genai-otel-bridge/commit/bd19f53730c9e5f01304fc60805aa205ebd0f3b4))
* assemble one pipeline per plan row in three passes ([#546](https://github.com/rknightion/genai-otel-bridge/issues/546)) ([ecfac8d](https://github.com/rknightion/genai-otel-bridge/commit/ecfac8dbada85f825c8d2902e16b4fc053560f91))
* assert a Portkey scope and send workspace_slug when a source has one ([#552](https://github.com/rknightion/genai-otel-bridge/issues/552)) ([b4004da](https://github.com/rknightion/genai-otel-bridge/commit/b4004da54ce4220dbbf1925e5fae0136b721e52b))
* build the composition root from an emitter factory and a telemetry factory ([#545](https://github.com/rknightion/genai-otel-bridge/issues/545)) ([3b790ef](https://github.com/rknightion/genai-otel-bridge/commit/3b790ef8dbb8bcb5e7dc7b3b1abed4b40696044b))
* carry tenant and pipeline labels and log attributes through self-telemetry ([#542](https://github.com/rknightion/genai-otel-bridge/issues/542)) ([dd50eea](https://github.com/rknightion/genai-otel-bridge/commit/dd50eeafa237950e6d77eb3aa96a9f2eababac71))
* group alert rules and dashboard by tenant and pipeline, add scope alerts ([#560](https://github.com/rknightion/genai-otel-bridge/issues/560)) ([d9044d1](https://github.com/rknightion/genai-otel-bridge/commit/d9044d1ae32909f3a4b3477eab1df9a2ada8642e))
* parse and validate the tenant config shape, refused as not yet enabled ([#554](https://github.com/rknightion/genai-otel-bridge/issues/554)) ([b637e16](https://github.com/rknightion/genai-otel-bridge/commit/b637e16ff2783a02bceb5f423425698592433b1b))
* read tenant secrets, block duplicate keys and assemble tenant rows ([#559](https://github.com/rknightion/genai-otel-bridge/issues/559)) ([bb6fc6b](https://github.com/rknightion/genai-otel-bridge/commit/bb6fc6b2b10ad50da9b1691371eb918790673ecc))
* render tenant configs and mount one optional secret per tenant in the chart ([#556](https://github.com/rknightion/genai-otel-bridge/issues/556)) ([c9a0877](https://github.com/rknightion/genai-otel-bridge/commit/c9a087794faea81673b471aaaaf2987679b9f314))
* resolve config into a plan and print its table and hash in -validate-config ([#544](https://github.com/rknightion/genai-otel-bridge/issues/544)) ([2faffaf](https://github.com/rknightion/genai-otel-bridge/commit/2faffaf410343f180b5f71f6c87a3aa10bb1ede5))
* resolve tenant-shape configs into plan rows with the resolve-phase rules ([#557](https://github.com/rknightion/genai-otel-bridge/issues/557)) ([a5627c3](https://github.com/rknightion/genai-otel-bridge/commit/a5627c3ab98980355ef25d77bbc5ec68f94b0712))


### Documentation

* align the multi-tenancy design with current main ([#519](https://github.com/rknightion/genai-otel-bridge/issues/519)) ([fb869d6](https://github.com/rknightion/genai-otel-bridge/commit/fb869d619bfeb617d6a44926d59a3ccd716f2572))
* correct epoch, memory and CI guidance ([#575](https://github.com/rknightion/genai-otel-bridge/issues/575)) ([9a3f982](https://github.com/rknightion/genai-otel-bridge/commit/9a3f9825de17bdeaccd58e622bce47ec5c27d699))
* describe the configmap checkpoint writer as it is ([#538](https://github.com/rknightion/genai-otel-bridge/issues/538)) ([99b66a1](https://github.com/rknightion/genai-otel-bridge/commit/99b66a19710a2f3c55fe88bc7274c7e850bcf662))
* document the tenant shape and amend the design record ([#562](https://github.com/rknightion/genai-otel-bridge/issues/562)) ([ff9e5ca](https://github.com/rknightion/genai-otel-bridge/commit/ff9e5ca02634ca9604a842f052edf0d8020c9f3d))
* realign the multi-tenancy design to one API key per workspace ([#514](https://github.com/rknightion/genai-otel-bridge/issues/514)) ([46574ee](https://github.com/rknightion/genai-otel-bridge/commit/46574eee3a336067980265953206cd47b5d7e93a))
* record answers to every multi-tenancy design question ([#539](https://github.com/rknightion/genai-otel-bridge/issues/539)) ([9c2d16f](https://github.com/rknightion/genai-otel-bridge/commit/9c2d16f3b047e394f40e2ffe4fe429924bf969cd))


### Build & CI

* include the publish just pin in renovate updates ([#572](https://github.com/rknightion/genai-otel-bridge/issues/572)) ([c5da7dc](https://github.com/rknightion/genai-otel-bridge/commit/c5da7dc4ef8b9cc8e555b6b18abbf053370e7cc8))

## [4.2.0](https://github.com/rknightion/genai-otel-bridge/compare/v4.1.0...v4.2.0) (2026-11-26)


### Features

* **selfobs:** label per-loop self-metrics with source and a distinct loop name ([#508](https://github.com/rknightion/genai-otel-bridge/issues/508)) ([eff9208](https://github.com/rknightion/genai-otel-bridge/commit/eff9208c8c939084aaff1f3620251d4919302513))
* **selfobs:** per-replica leader gauge, runtime memory gauges and a max_response_bytes bound ([#497](https://github.com/rknightion/genai-otel-bridge/issues/497)) ([6dec081](https://github.com/rknightion/genai-otel-bridge/commit/6dec0811fd4f23c6b8a7909c7df9193ce04c0e7d))


### Bug Fixes

* align portkey analytics windows to the minute ([#484](https://github.com/rknightion/genai-otel-bridge/issues/484)) ([f2a7dd0](https://github.com/rknightion/genai-otel-bridge/commit/f2a7dd06112887c8cfcafd302b3db6dd2e342067))
* **ci:** serialise publish per commit, read ci-success in one request and drop private names ([#494](https://github.com/rknightion/genai-otel-bridge/issues/494)) ([d390bff](https://github.com/rknightion/genai-otel-bridge/commit/d390bffc98bfc85f72485b084a00fe7fb226f833))
* **config:** close the queue, secret and chart-default config gaps ([#485](https://github.com/rknightion/genai-otel-bridge/issues/485)) ([290f31a](https://github.com/rknightion/genai-otel-bridge/commit/290f31ad30a73965eec710de78f93a18e59f090d))
* **coordinate:** lease epoch baseline, lease epoch read retry and dynamodb renew deadline ([#498](https://github.com/rknightion/genai-otel-bridge/issues/498)) ([2466df9](https://github.com/rknightion/genai-otel-bridge/commit/2466df9c0ddab9e418cad5ae78a5e57e57807e6f))
* default-install the chart cleanly and align manual publish tags ([#483](https://github.com/rknightion/genai-otel-bridge/issues/483)) ([fec8847](https://github.com/rknightion/genai-otel-bridge/commit/fec8847be07e9cfaf5a3714e4a145d1ef101e127))
* **deps:** update go modules (non-major) ([#308](https://github.com/rknightion/genai-otel-bridge/issues/308)) ([cbba28a](https://github.com/rknightion/genai-otel-bridge/commit/cbba28a7559399d4e1ccc355ed55e995b25ab55e))
* **deps:** update go modules (non-major) ([#427](https://github.com/rknightion/genai-otel-bridge/issues/427)) ([e037cfc](https://github.com/rknightion/genai-otel-bridge/commit/e037cfcc72fe6b25d853a05efc4dbb6cdd70c244))
* **deps:** update go modules (non-major) ([#480](https://github.com/rknightion/genai-otel-bridge/issues/480)) ([d592467](https://github.com/rknightion/genai-otel-bridge/commit/d592467b83f46f7eae12e01b31091d33d329e135))
* **deps:** update kubernetes libraries to v0.37.2 ([#311](https://github.com/rknightion/genai-otel-bridge/issues/311)) ([e4eceb4](https://github.com/rknightion/genai-otel-bridge/commit/e4eceb4d6348b0aee370873beee47c4ba3154366))
* **deps:** update kubernetes libraries to v0.37.3 ([#477](https://github.com/rknightion/genai-otel-bridge/issues/477)) ([45ea3fd](https://github.com/rknightion/genai-otel-bridge/commit/45ea3fd3177d8660a770899b122ea96c2d6aae59))
* **deps:** update module github.com/grafana/pyroscope-go to v1.5.0 ([#428](https://github.com/rknightion/genai-otel-bridge/issues/428)) ([1b64639](https://github.com/rknightion/genai-otel-bridge/commit/1b64639531a2bc9a04560f26e57829426258b523))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.3 ([#423](https://github.com/rknightion/genai-otel-bridge/issues/423)) ([1ac2ffd](https://github.com/rknightion/genai-otel-bridge/commit/1ac2ffd18ef60ec798a4ab99a0a7461be606f915))
* **emit:** attempt every split chunk before returning an advance-past reject ([#482](https://github.com/rknightion/genai-otel-bridge/issues/482)) ([6ad264f](https://github.com/rknightion/genai-otel-bridge/commit/6ad264f456e4b1d7c772e8ff99ef245dc940e76b))
* file checkpoint guards and doc statements the tree contradicts ([#349](https://github.com/rknightion/genai-otel-bridge/issues/349)) ([5836f55](https://github.com/rknightion/genai-otel-bridge/commit/5836f55add6fb66f5146185d03c7df4a1af42592))
* **grafana:** close the self-obs alert gaps (oversize park, PollerStale self-resolve, degraded and partial-success) and the LangSmith window-total rules ([#490](https://github.com/rknightion/genai-otel-bridge/issues/490)) ([42f825f](https://github.com/rknightion/genai-otel-bridge/commit/42f825f1d648866a7cacb9d59340a78b9d889e53))
* **guard:** count active label sets against the cardinality budget ([#492](https://github.com/rknightion/genai-otel-bridge/issues/492)) ([bfbf1ef](https://github.com/rknightion/genai-otel-bridge/commit/bfbf1efe50070fbf72de2a07146e73c6ebdd6e6b))
* make -validate-config run Build, guard doc example configs, correct the coordinator=none warning ([#486](https://github.com/rknightion/genai-otel-bridge/issues/486)) ([8c75f5e](https://github.com/rknightion/genai-otel-bridge/commit/8c75f5e15c1834e2007ff6a9427c361df3d4b4f9))
* portkey logs_export - chunk-boundary wedge, lost jobs, create schema, backfill skip, settings validation ([#487](https://github.com/rknightion/genai-otel-bridge/issues/487)) ([76e069a](https://github.com/rknightion/genai-otel-bridge/commit/76e069af7399fdddbcb2004db6801935dcbbb3b2))
* reject flattened content-floor keys in vendor opt-in validators ([#496](https://github.com/rknightion/genai-otel-bridge/issues/496)) ([e19c406](https://github.com/rknightion/genai-otel-bridge/commit/e19c4067e6c97e81a70cb3eab07bf0e750f8a45d))
* repair Renovate, tool-install and forbidden-words tooling ([#493](https://github.com/rknightion/genai-otel-bridge/issues/493)) ([ae225ed](https://github.com/rknightion/genai-otel-bridge/commit/ae225ed8a4e51a4eae149c48557335669dc7a719))
* **schedule:** back off on fenced writes and quota, stop counting cancellations ([#489](https://github.com/rknightion/genai-otel-bridge/issues/489)) ([6e01619](https://github.com/rknightion/genai-otel-bridge/commit/6e0161974baebf84880d9f04f2cb89158b2d8fab))
* **schedule:** honest last_success, queue depth and log-loop catch-up, with logs-plane and honesty guards ([#500](https://github.com/rknightion/genai-otel-bridge/issues/500)) ([8f3633e](https://github.com/rknightion/genai-otel-bridge/commit/8f3633ec0a19035681f8f4a62ea9b83d307d3404))
* seed alerted {loop, reason} counters at 0 so the first event fires ([#504](https://github.com/rknightion/genai-otel-bridge/issues/504)) ([22efba0](https://github.com/rknightion/genai-otel-bridge/commit/22efba0e9091850a8fb06d4e2f7a7ca9e73e471d))
* snapshot loops emit once per stamp, count truncation and endpoint failures, tighten langsmith inputs ([#491](https://github.com/rknightion/genai-otel-bridge/issues/491)) ([c99d7f2](https://github.com/rknightion/genai-otel-bridge/commit/c99d7f2afba0c1b7908485b6690bee9bfa2588c5))


### Documentation

* correct design-record statements the code now contradicts ([#503](https://github.com/rknightion/genai-otel-bridge/issues/503)) ([83b27f2](https://github.com/rknightion/genai-otel-bridge/commit/83b27f289a762f17652a6940b1db289c66af0eac))
* design-record sweep, owner-decided doc facts, pointer fixes and test pruning ([#488](https://github.com/rknightion/genai-otel-bridge/issues/488)) ([84cd867](https://github.com/rknightion/genai-otel-bridge/commit/84cd867f75c75d140efe0c56bb9a86297c55f971))


### Build & CI

* align security workflows with the fleet standard ([9d33ed5](https://github.com/rknightion/genai-otel-bridge/commit/9d33ed56ad654d944b2e931ab5cbf9acbc3480f6))
* align the CI gate legs with just check and pin the hygiene tools ([#506](https://github.com/rknightion/genai-otel-bridge/issues/506)) ([3681ee0](https://github.com/rknightion/genai-otel-bridge/commit/3681ee0592e0edd859bc79641625bf4bde6f4679))
* run PR metadata checks in their own workflow so body edits do not restart CI ([#474](https://github.com/rknightion/genai-otel-bridge/issues/474)) ([07a88cd](https://github.com/rknightion/genai-otel-bridge/commit/07a88cd3317a43a0aa83550cb31cf6488164a2c1))
* share build and acceptance setup ([7b9f546](https://github.com/rknightion/genai-otel-bridge/commit/7b9f546d8672ee11f19e52e838a71382b3c77bd4))

## [4.1.0](https://github.com/rknightion/genai-otel-bridge/compare/v4.0.0...v4.1.0) (2026-11-13)


### Features

* **helm:** add extraEnvFrom to load env from additional Secrets or ConfigMaps ([#348](https://github.com/rknightion/genai-otel-bridge/issues/348)) ([fb4bd84](https://github.com/rknightion/genai-otel-bridge/commit/fb4bd84f2fba9dbf5517c1fe46f9f2b28c43334f))


### Bug Fixes

* **deps:** update go modules (non-major) ([#303](https://github.com/rknightion/genai-otel-bridge/issues/303)) ([182bb41](https://github.com/rknightion/genai-otel-bridge/commit/182bb417a8dbf53abfceb298cd8f5795d1564514))
* flatten e2e utility image for containerd Docker ([c6d89be](https://github.com/rknightion/genai-otel-bridge/commit/c6d89be03ec4bcae30079db4bdb160b59488cbd9))


### Documentation

* add the multi-tenancy design ([#347](https://github.com/rknightion/genai-otel-bridge/issues/347)) ([2a63d63](https://github.com/rknightion/genai-otel-bridge/commit/2a63d63eaa2f4bfdbde7a6aa7b5fe2b8389bab36))


### Build & CI

* **auto-rc:** only cut RCs for pushes from this repository ([1047b0c](https://github.com/rknightion/genai-otel-bridge/commit/1047b0c48143f8e8765342987b44a39e1740af1b))
* clear the zizmor findings that fail fork pull requests ([6da4fe1](https://github.com/rknightion/genai-otel-bridge/commit/6da4fe189955b583f3e39861c72778553deee0bf))
* fail pull requests on zizmor findings through ci-success ([#345](https://github.com/rknightion/genai-otel-bridge/issues/345)) ([9be4570](https://github.com/rknightion/genai-otel-bridge/commit/9be45704493a467527ab3e8ccb870ae14eecb69e))
* wire the GitHub issue tracker tools (just tracker, evidence and privacy checks) ([04471eb](https://github.com/rknightion/genai-otel-bridge/commit/04471ebcdd666d7b4b5e9aa35fa197164bbffadf))

## [4.0.0](https://github.com/rknightion/genai-otel-bridge/compare/v3.0.1...v4.0.0) (2026-10-21)


### ⚠ BREAKING CHANGES

* genai_otel_bridge_source_graph_unavailable_total is retired; use genai_otel_bridge_source_capability_total and genai_otel_bridge_source_data_incomplete_total.

### Features

* AWS ECS deployment target (DynamoDB-backed HA) ([#13](https://github.com/rknightion/genai-otel-bridge/issues/13)) ([f6f0d61](https://github.com/rknightion/genai-otel-bridge/commit/f6f0d61df6e3179ae6f7ea88e77fa9cb4538c4fc))
* **chart:** add Artifact Hub metadata and point home at the docs site ([8e721fd](https://github.com/rknightion/genai-otel-bridge/commit/8e721fd43e05d5d2738e5037d4928ae882201e59))
* **docs:** align docs site with m7kni.io brand + server-side SEO/LLM metadata ([c272581](https://github.com/rknightion/genai-otel-bridge/commit/c2725814fedf2e4f1a117392eac3c94ad63a3729)), closes [#26](https://github.com/rknightion/genai-otel-bridge/issues/26)
* **docs:** take the fleet project icon for the site logo and favicon ([1656254](https://github.com/rknightion/genai-otel-bridge/commit/16562543ca8f2307cb5cbb9ff9e36d51460c22fc))
* **docs:** take the fleet-generated social card ([45c97b9](https://github.com/rknightion/genai-otel-bridge/commit/45c97b9c19ffef05398efeb16d82f472d500f4e5))
* emit native self-observability histograms ([35b2dfb](https://github.com/rknightion/genai-otel-bridge/commit/35b2dfba437053b85c981c0e22f0ea8965e6c0e8))
* generate drift-guarded telemetry catalogue into docs/telemetry.md ([cfd4ad4](https://github.com/rknightion/genai-otel-bridge/commit/cfd4ad46ab3f3843a8e94673295bb09c8ea553b5))
* **langsmith:** add usage loop for platform cost-driver metrics ([f75be9a](https://github.com/rknightion/genai-otel-bridge/commit/f75be9a6660fce190ed71ffc2ae601b76f04be59))
* mint release-please token from the OpenBao broker ([25413e3](https://github.com/rknightion/genai-otel-bridge/commit/25413e365f2e2b0f21358f1807727a0e5bebe652))
* mint the docs-sync token from the OpenBao broker ([8ce848f](https://github.com/rknightion/genai-otel-bridge/commit/8ce848f5e1b97531767ab2f0d6bc77a7c29cadb9))
* relicense from AGPL-3.0-only to Apache-2.0 ([bfd95f4](https://github.com/rknightion/genai-otel-bridge/commit/bfd95f4237392a2fb75f67e7d2cb6af0bb8186dc))
* split source capability and incomplete-data metrics ([90f96ef](https://github.com/rknightion/genai-otel-bridge/commit/90f96ef5e17150646b9e8f63c40d2ba58189f786))
* third-party license notices + SBOMs as release artifacts ([f8cf300](https://github.com/rknightion/genai-otel-bridge/commit/f8cf300a3d47e7a1fe862fbb2cf3c7170b37fcb3))
* trace and measure emit processing ([dbf5e4f](https://github.com/rknightion/genai-otel-bridge/commit/dbf5e4f2c1b9ddea6b5a5153d2de0c8ba6f7b4d2))
* trace checkpoint commit outcomes ([6d71243](https://github.com/rknightion/genai-otel-bridge/commit/6d712435c3c9996cb82b9c598b92577c80c82ac5))
* trace Portkey export lifecycle ([c6e822f](https://github.com/rknightion/genai-otel-bridge/commit/c6e822fe742f9f4878b04abab8a8f8eae1fea5c8))


### Bug Fixes

* **app:** fail fast on unknown loop names and bound the health server's header read ([609112c](https://github.com/rknightion/genai-otel-bridge/commit/609112c9027b2a85634ea1e6b9ce67df024efa05)), closes [#40](https://github.com/rknightion/genai-otel-bridge/issues/40) [#72](https://github.com/rknightion/genai-otel-bridge/issues/72)
* author is Rob Knight, not Rob Knighton ([28ce9da](https://github.com/rknightion/genai-otel-bridge/commit/28ce9da4d541692a1a15823aa159adedafa7d8d7))
* block unspecified address in SSRF guard and correct publish-pipeline docs ([44c8c9e](https://github.com/rknightion/genai-otel-bridge/commit/44c8c9e85912a727938063f54b4179e9e5891b31)), closes [#96](https://github.com/rknightion/genai-otel-bridge/issues/96) [#67](https://github.com/rknightion/genai-otel-bridge/issues/67)
* **changelog:** demote the duplicate mid-file Changelog heading ([fcdef67](https://github.com/rknightion/genai-otel-bridge/commit/fcdef674b76af167a74d7f1c26d113f9713d87da))
* **checkpoint:** reject unencodable watermark times and stop masking failed file writes ([44cd89a](https://github.com/rknightion/genai-otel-bridge/commit/44cd89a442a401036db8fcbfbe91ee4e83b4fb90)), closes [#81](https://github.com/rknightion/genai-otel-bridge/issues/81) [#82](https://github.com/rknightion/genai-otel-bridge/issues/82)
* **ci,docs:** gate edge publish on CI, align make ci/gate, and correct doc drift ([54fd99f](https://github.com/rknightion/genai-otel-bridge/commit/54fd99f5f99e3b7df97339c14ec3fb9146851edb)), closes [#107](https://github.com/rknightion/genai-otel-bridge/issues/107) [#109](https://github.com/rknightion/genai-otel-bridge/issues/109) [#115](https://github.com/rknightion/genai-otel-bridge/issues/115) [#118](https://github.com/rknightion/genai-otel-bridge/issues/118) [#123](https://github.com/rknightion/genai-otel-bridge/issues/123) [#131](https://github.com/rknightion/genai-otel-bridge/issues/131) [#135](https://github.com/rknightion/genai-otel-bridge/issues/135) [#136](https://github.com/rknightion/genai-otel-bridge/issues/136)
* **ci:** consume shared ubuntu 26.04 actionlint compatibility release ([0f0bab4](https://github.com/rknightion/genai-otel-bridge/commit/0f0bab49dfb19b2727d349a51fd7dbbbc224b819))
* **ci:** correct image-tag docs, remove orphaned VERSION, retire superseded pin note ([19d0612](https://github.com/rknightion/genai-otel-bridge/commit/19d061266288eb44c749b033937b9fcd89505c0a)), closes [#36](https://github.com/rknightion/genai-otel-bridge/issues/36) [#69](https://github.com/rknightion/genai-otel-bridge/issues/69) [#70](https://github.com/rknightion/genai-otel-bridge/issues/70)
* **cleanup:** retain the leader Lease alongside the checkpoint on uninstall ([90bc41a](https://github.com/rknightion/genai-otel-bridge/commit/90bc41a852dfc8b150650612a094c2c563c159b9)), closes [#33](https://github.com/rknightion/genai-otel-bridge/issues/33)
* **config:** close validation gaps that let broken configs load ([96332f2](https://github.com/rknightion/genai-otel-bridge/commit/96332f2f93f09468817c647b97010ba90b0ca7e9)), closes [#38](https://github.com/rknightion/genai-otel-bridge/issues/38) [#39](https://github.com/rknightion/genai-otel-bridge/issues/39) [#41](https://github.com/rknightion/genai-otel-bridge/issues/41) [#46](https://github.com/rknightion/genai-otel-bridge/issues/46) [#52](https://github.com/rknightion/genai-otel-bridge/issues/52)
* **config:** default queue depth/bytes and reject the dead telemetry metric_interval ([e1b99ae](https://github.com/rknightion/genai-otel-bridge/commit/e1b99ae3ecc65867e1f78bcd7c22b6b8171fc222)), closes [#113](https://github.com/rknightion/genai-otel-bridge/issues/113) [#114](https://github.com/rknightion/genai-otel-bridge/issues/114)
* **coordinate:** bound renew, fix self-lockout, classify leadership-loss, require identity ([a17b740](https://github.com/rknightion/genai-otel-bridge/commit/a17b7407dee8986ee20c27df8c30c4f67965ac51)), closes [#30](https://github.com/rknightion/genai-otel-bridge/issues/30) [#74](https://github.com/rknightion/genai-otel-bridge/issues/74) [#84](https://github.com/rknightion/genai-otel-bridge/issues/84) [#87](https://github.com/rknightion/genai-otel-bridge/issues/87)
* **deploy:** add graph-unavailable alert, HEALTHCHECK, REPLICAS env, netpol scoping, dockerignore ([61b626b](https://github.com/rknightion/genai-otel-bridge/commit/61b626b82013d04b85fcfb1de4a488f77b3626ff)), closes [#119](https://github.com/rknightion/genai-otel-bridge/issues/119) [#124](https://github.com/rknightion/genai-otel-bridge/issues/124) [#125](https://github.com/rknightion/genai-otel-bridge/issues/125) [#126](https://github.com/rknightion/genai-otel-bridge/issues/126) [#127](https://github.com/rknightion/genai-otel-bridge/issues/127) [#128](https://github.com/rknightion/genai-otel-bridge/issues/128)
* **deploy:** correct ECS IAM/GOMEMLIMIT, chart image pin, ESO/netpol rendering, and drift ([8b85de9](https://github.com/rknightion/genai-otel-bridge/commit/8b85de950b5e4cc2e188d40541c571725b5e28c7)), closes [#31](https://github.com/rknightion/genai-otel-bridge/issues/31) [#32](https://github.com/rknightion/genai-otel-bridge/issues/32) [#47](https://github.com/rknightion/genai-otel-bridge/issues/47) [#49](https://github.com/rknightion/genai-otel-bridge/issues/49) [#50](https://github.com/rknightion/genai-otel-bridge/issues/50) [#85](https://github.com/rknightion/genai-otel-bridge/issues/85) [#86](https://github.com/rknightion/genai-otel-bridge/issues/86)
* **deps:** align Go 1.27.3 and refresh container trust stores ([d801217](https://github.com/rknightion/genai-otel-bridge/commit/d80121737b22ebae55031725d8b0f1d1aa0d503e))
* **deps:** update go modules (non-major) ([#151](https://github.com/rknightion/genai-otel-bridge/issues/151)) ([6f6ac37](https://github.com/rknightion/genai-otel-bridge/commit/6f6ac37cc40fdb537bd654fbab5a9d9b13a063e0))
* **deps:** update go modules (non-major) ([#156](https://github.com/rknightion/genai-otel-bridge/issues/156)) ([960e9d4](https://github.com/rknightion/genai-otel-bridge/commit/960e9d428f87cfb2ac61c71d86a9dd5ed32323a2))
* **deps:** update go modules (non-major) ([#159](https://github.com/rknightion/genai-otel-bridge/issues/159)) ([c9857ce](https://github.com/rknightion/genai-otel-bridge/commit/c9857ce0f90cc191b452e886fd111096c836b312))
* **deps:** update go modules (non-major) ([#174](https://github.com/rknightion/genai-otel-bridge/issues/174)) ([761a872](https://github.com/rknightion/genai-otel-bridge/commit/761a872f772f6bd4e75efea165f71cae3b39a87a))
* **deps:** update go modules (non-major) ([#181](https://github.com/rknightion/genai-otel-bridge/issues/181)) ([3dbf7ce](https://github.com/rknightion/genai-otel-bridge/commit/3dbf7cef28f69b8c546f84b60777572fe31d884c))
* **deps:** update go modules (non-major) ([#182](https://github.com/rknightion/genai-otel-bridge/issues/182)) ([4bd6741](https://github.com/rknightion/genai-otel-bridge/commit/4bd67410334142d56ceb3e5a734b96f4e839d373))
* **deps:** update go modules (non-major) ([#184](https://github.com/rknightion/genai-otel-bridge/issues/184)) ([22a3271](https://github.com/rknightion/genai-otel-bridge/commit/22a32713984da4c238ffe908d1a4553ae9bc9dbc))
* **deps:** update go modules (non-major) ([#190](https://github.com/rknightion/genai-otel-bridge/issues/190)) ([fd21361](https://github.com/rknightion/genai-otel-bridge/commit/fd21361a663826bc8bde61cb05991d19f3b4566e))
* **deps:** update go modules (non-major) ([#193](https://github.com/rknightion/genai-otel-bridge/issues/193)) ([f0edcd2](https://github.com/rknightion/genai-otel-bridge/commit/f0edcd2d9f8ee00102ed05a602786133e48d8b94))
* **deps:** update go modules (non-major) ([#197](https://github.com/rknightion/genai-otel-bridge/issues/197)) ([a293ad1](https://github.com/rknightion/genai-otel-bridge/commit/a293ad1ae865ff5d31f4a75346ff7275f63689e1))
* **deps:** update go modules (non-major) ([#204](https://github.com/rknightion/genai-otel-bridge/issues/204)) ([e12432d](https://github.com/rknightion/genai-otel-bridge/commit/e12432d10cfbcc77bc48e927fbf17e7c4b4d9dfa))
* **deps:** update go modules (non-major) ([#206](https://github.com/rknightion/genai-otel-bridge/issues/206)) ([8c3bac1](https://github.com/rknightion/genai-otel-bridge/commit/8c3bac104ceb6864fa1df62a9ffc09a232a73877))
* **deps:** update go modules (non-major) ([#209](https://github.com/rknightion/genai-otel-bridge/issues/209)) ([23db074](https://github.com/rknightion/genai-otel-bridge/commit/23db0749998f30df11c483a883725d0a677051d7))
* **deps:** update go modules (non-major) ([#212](https://github.com/rknightion/genai-otel-bridge/issues/212)) ([aa087df](https://github.com/rknightion/genai-otel-bridge/commit/aa087df3168acd5450372af9d10a7156fa6978be))
* **deps:** update go modules (non-major) ([#214](https://github.com/rknightion/genai-otel-bridge/issues/214)) ([09c668f](https://github.com/rknightion/genai-otel-bridge/commit/09c668f9e76f5fb714fd1cb93608812b30b789fe))
* **deps:** update go modules (non-major) ([#22](https://github.com/rknightion/genai-otel-bridge/issues/22)) ([dd2f4b4](https://github.com/rknightion/genai-otel-bridge/commit/dd2f4b455cf0b315203c9eb47e42fbdc796ff62a))
* **deps:** update go modules (non-major) ([#228](https://github.com/rknightion/genai-otel-bridge/issues/228)) ([f04a9eb](https://github.com/rknightion/genai-otel-bridge/commit/f04a9eb088d86ca8a6c653044d5c2ca4a9f90412))
* **deps:** update go modules (non-major) ([#235](https://github.com/rknightion/genai-otel-bridge/issues/235)) ([f0974a6](https://github.com/rknightion/genai-otel-bridge/commit/f0974a60c6dc66a1a08110c9dcd4bae6e919c52c))
* **deps:** update go modules (non-major) ([#239](https://github.com/rknightion/genai-otel-bridge/issues/239)) ([bcea465](https://github.com/rknightion/genai-otel-bridge/commit/bcea465bef600e88f25b2bb5d24b2eb864f730d1))
* **deps:** update go modules (non-major) ([#250](https://github.com/rknightion/genai-otel-bridge/issues/250)) ([890351d](https://github.com/rknightion/genai-otel-bridge/commit/890351d4e819225ec11ab0b481ded630a9304621))
* **deps:** update go modules (non-major) ([#27](https://github.com/rknightion/genai-otel-bridge/issues/27)) ([d6f1811](https://github.com/rknightion/genai-otel-bridge/commit/d6f18119e37a4f2ed84ebcac76bc3420a9a03d8f))
* **deps:** update go modules (non-major) ([#271](https://github.com/rknightion/genai-otel-bridge/issues/271)) ([f531d80](https://github.com/rknightion/genai-otel-bridge/commit/f531d80e14350c8769ca991ad1b2605c5f4c3313))
* **deps:** update go modules (non-major) ([#274](https://github.com/rknightion/genai-otel-bridge/issues/274)) ([c4f8dfa](https://github.com/rknightion/genai-otel-bridge/commit/c4f8dfa4768bfafeaa582547dc4b9808de3ecdb2))
* **deps:** update go modules (non-major) ([#275](https://github.com/rknightion/genai-otel-bridge/issues/275)) ([368dc51](https://github.com/rknightion/genai-otel-bridge/commit/368dc512ad7dd0114b6aaf044c0f8ba7f63847de))
* **deps:** update kubernetes libraries ([#6](https://github.com/rknightion/genai-otel-bridge/issues/6)) ([71166a3](https://github.com/rknightion/genai-otel-bridge/commit/71166a34d4e8c9cfab655048056a0b19d8020670))
* **deps:** update kubernetes libraries to v0.36.3 ([#177](https://github.com/rknightion/genai-otel-bridge/issues/177)) ([3424b4f](https://github.com/rknightion/genai-otel-bridge/commit/3424b4f928c89a9f3cc4ca7c8327f3f5e89c4776))
* **deps:** update kubernetes libraries to v0.36.4 ([#201](https://github.com/rknightion/genai-otel-bridge/issues/201)) ([8c0a1c4](https://github.com/rknightion/genai-otel-bridge/commit/8c0a1c48fb4fec046c618cf92bd2e2fe2bed381a))
* **deps:** update kubernetes libraries to v0.37.0 ([#208](https://github.com/rknightion/genai-otel-bridge/issues/208)) ([d43c38c](https://github.com/rknightion/genai-otel-bridge/commit/d43c38c96a758769f7a2e41988b5333a1f77667e))
* **deps:** update kubernetes libraries to v0.37.1 ([#248](https://github.com/rknightion/genai-otel-bridge/issues/248)) ([fc09ced](https://github.com/rknightion/genai-otel-bridge/commit/fc09ced898dd1084d76b96c05880646ada058f89))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.62.0 ([#178](https://github.com/rknightion/genai-otel-bridge/issues/178)) ([2b6964c](https://github.com/rknightion/genai-otel-bridge/commit/2b6964cc32792e024b36d036e587034303db8098))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.63.0 ([#187](https://github.com/rknightion/genai-otel-bridge/issues/187)) ([c647eb7](https://github.com/rknightion/genai-otel-bridge/commit/c647eb77745709b04cf56c4533d7dffd92593aa1))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.69.0 ([#240](https://github.com/rknightion/genai-otel-bridge/issues/240)) ([b1fec6b](https://github.com/rknightion/genai-otel-bridge/commit/b1fec6b8dc36fa2bfb596f94a8476b58c490951d))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.70.0 ([#258](https://github.com/rknightion/genai-otel-bridge/issues/258)) ([43e4fd6](https://github.com/rknightion/genai-otel-bridge/commit/43e4fd657ef2aa9d0f4af7d719cda08f5fc63e1b))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.71.0 ([#284](https://github.com/rknightion/genai-otel-bridge/issues/284)) ([7481442](https://github.com/rknightion/genai-otel-bridge/commit/748144235b4fd1c4ca8bd113a2fe8356f0fead28))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/dynamodb to v1.72.0 ([#287](https://github.com/rknightion/genai-otel-bridge/issues/287)) ([a0f5d84](https://github.com/rknightion/genai-otel-bridge/commit/a0f5d842602a0099be932450e351373549b4a974))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.0 ([#28](https://github.com/rknightion/genai-otel-bridge/issues/28)) ([16a9272](https://github.com/rknightion/genai-otel-bridge/commit/16a927208c58f3ab9fea6e44cd679248a5b9d344))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.1 ([#157](https://github.com/rknightion/genai-otel-bridge/issues/157)) ([1a6ee1a](https://github.com/rknightion/genai-otel-bridge/commit/1a6ee1a0a8eefcef9adcdd01a3886fb3dc14ce04))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.2 ([#194](https://github.com/rknightion/genai-otel-bridge/issues/194)) ([c60a36e](https://github.com/rknightion/genai-otel-bridge/commit/c60a36eaccca7da6c31cff5a06738a636e3d8f02))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.3 ([#259](https://github.com/rknightion/genai-otel-bridge/issues/259)) ([359ba9c](https://github.com/rknightion/genai-otel-bridge/commit/359ba9c68487df2c07c814455ecce8d1f0cda133))
* **deps:** update module go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp to v0.70.0 ([#186](https://github.com/rknightion/genai-otel-bridge/issues/186)) ([592764c](https://github.com/rknightion/genai-otel-bridge/commit/592764cb544b22d7c4affb13e51f3f50acc01ee5))
* **deps:** update module go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp to v0.71.0 ([#207](https://github.com/rknightion/genai-otel-bridge/issues/207)) ([5f4d613](https://github.com/rknightion/genai-otel-bridge/commit/5f4d613056617d22df830c0b17e14e99149b44e0))
* **deps:** update module go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp to v0.72.0 ([#263](https://github.com/rknightion/genai-otel-bridge/issues/263)) ([1bb6c2b](https://github.com/rknightion/genai-otel-bridge/commit/1bb6c2ba46a1a7154d6a79bbd7b1d6506e28328f))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.11.0 ([#175](https://github.com/rknightion/genai-otel-bridge/issues/175)) ([f94115a](https://github.com/rknightion/genai-otel-bridge/commit/f94115a59fa663b4527d83a506fe25121b3bec6f))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.11.1 ([#256](https://github.com/rknightion/genai-otel-bridge/issues/256)) ([1ba1468](https://github.com/rknightion/genai-otel-bridge/commit/1ba14681a14354aa59b6db79d3cfb65047c0c8ca))
* **deps:** update module golang.org/x/time to v0.16.0 ([#233](https://github.com/rknightion/genai-otel-bridge/issues/233)) ([f366dc6](https://github.com/rknightion/genai-otel-bridge/commit/f366dc6fe9d25bd59bd2992e1e8dd0ca1388ff54))
* **deps:** update module google.golang.org/protobuf to v1.36.12 ([#191](https://github.com/rknightion/genai-otel-bridge/issues/191)) ([b55b187](https://github.com/rknightion/genai-otel-bridge/commit/b55b187816e6d0567b60869d84f670f5fbc5c542))
* **deps:** update module k8s.io/apimachinery to v0.36.3 ([#176](https://github.com/rknightion/genai-otel-bridge/issues/176)) ([fda402e](https://github.com/rknightion/genai-otel-bridge/commit/fda402e9df4e3c9c917717579e2a50dbe06bcc78))
* **deps:** update module k8s.io/client-go to v0.36.4 ([#202](https://github.com/rknightion/genai-otel-bridge/issues/202)) ([3a83d90](https://github.com/rknightion/genai-otel-bridge/commit/3a83d90b38bff250f0dedbda54aa8978168883d2))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.0 ([#231](https://github.com/rknightion/genai-otel-bridge/issues/231)) ([7118d28](https://github.com/rknightion/genai-otel-bridge/commit/7118d28978d721e31aa9d90bb078c3563476d178))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.1 ([#237](https://github.com/rknightion/genai-otel-bridge/issues/237)) ([52149d7](https://github.com/rknightion/genai-otel-bridge/commit/52149d7b90e18cd746aa053d903c195a308f5535))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.2 ([#260](https://github.com/rknightion/genai-otel-bridge/issues/260)) ([8404982](https://github.com/rknightion/genai-otel-bridge/commit/8404982eacb375b2a268d587d76e3cd73a5d13ba))
* **deps:** update opentelemetry to v1.45.0 ([#185](https://github.com/rknightion/genai-otel-bridge/issues/185)) ([b10fc28](https://github.com/rknightion/genai-otel-bridge/commit/b10fc28c6388c0c69daf736d8544290e6b1ca2b9))
* **deps:** update opentelemetry to v1.46.0 ([#205](https://github.com/rknightion/genai-otel-bridge/issues/205)) ([8bbea60](https://github.com/rknightion/genai-otel-bridge/commit/8bbea60b8c2c9544410181514f14792876883068))
* **deps:** update opentelemetry to v1.47.0 ([#262](https://github.com/rknightion/genai-otel-bridge/issues/262)) ([9047f3c](https://github.com/rknightion/genai-otel-bridge/commit/9047f3ce225a4a02ee602810719ce2ea03b2c246))
* **docs:** reword main.html comment so it doesn't trip the hub build guard ([7c43023](https://github.com/rknightion/genai-otel-bridge/commit/7c4302381330d41ad28c6ca976218ac03aa081b7)), closes [#26](https://github.com/rknightion/genai-otel-bridge/issues/26)
* **ecs:** build task IAM policy as a literal list, not jsondecode of a deferred data source ([60243f2](https://github.com/rknightion/genai-otel-bridge/commit/60243f26f1074ef567c8045de2430d5f70fbea0e))
* **emit:** count OTLP 200 partial_success rejects instead of silently dropping ([6ec9e1e](https://github.com/rknightion/genai-otel-bridge/commit/6ec9e1e34cea626428dc5ec95e5caa6a410d981d)), closes [#80](https://github.com/rknightion/genai-otel-bridge/issues/80)
* **emit:** never follow redirects on the OTLP emit leg ([b11b232](https://github.com/rknightion/genai-otel-bridge/commit/b11b2328197aa12b3b41747693191915ffbe08dd)), closes [#29](https://github.com/rknightion/genai-otel-bridge/issues/29)
* **guard:** harden content-egress floor and cardinality-budget correctness ([1ef0d83](https://github.com/rknightion/genai-otel-bridge/commit/1ef0d835e48f09de6d55afd9355f7d81680f5df0)), closes [#75](https://github.com/rknightion/genai-otel-bridge/issues/75) [#95](https://github.com/rknightion/genai-otel-bridge/issues/95) [#51](https://github.com/rknightion/genai-otel-bridge/issues/51) [#97](https://github.com/rknightion/genai-otel-bridge/issues/97) [#99](https://github.com/rknightion/genai-otel-bridge/issues/99)
* **guard:** scope the content denylist per-loop so an opt-in can't widen another loop's allowed set ([8e42dd8](https://github.com/rknightion/genai-otel-bridge/commit/8e42dd8a27f14f612011ac0324ca9fd4ece1a242)), closes [#130](https://github.com/rknightion/genai-otel-bridge/issues/130)
* **ha:** auto-heal Noop epoch from stored checkpoint on HA→none downgrade ([83cf358](https://github.com/rknightion/genai-otel-bridge/commit/83cf358529efaf87385415f24e4be564c56a4ce8)), closes [#45](https://github.com/rknightion/genai-otel-bridge/issues/45)
* **helm:** give kubeconform the CRD schemas for ExternalSecret + SecretStore ([dcfb24f](https://github.com/rknightion/genai-otel-bridge/commit/dcfb24fbd91b9789fcb7cc6e930649c9a40ef617))
* **helm:** restore the doubled braces in the CRD schema URL ([ea6bf52](https://github.com/rknightion/genai-otel-bridge/commit/ea6bf52de35aab66275253e98b197ac4f9941642))
* honor Retry-After, align checkpoint RMW budgets, re-campaign on lease lapse ([52a3f3f](https://github.com/rknightion/genai-otel-bridge/commit/52a3f3f9bca169de53926c6c9ee2993065ce1d28)), closes [#122](https://github.com/rknightion/genai-otel-bridge/issues/122) [#116](https://github.com/rknightion/genai-otel-bridge/issues/116) [#110](https://github.com/rknightion/genai-otel-bridge/issues/110)
* **notices:** use the /v2 module path for go-licenses ([262acb5](https://github.com/rknightion/genai-otel-bridge/commit/262acb55016a0a3ded26d12038ba9bb4f1aef737))
* pass the JWT role explicitly for docs-sync ([8e587eb](https://github.com/rknightion/genai-otel-bridge/commit/8e587eb00f3ef68a2fa1c614ccb1dfc90aec39f3))
* **portkey:** correct groups metric names in signals catalogue and docs ([2b2ba3f](https://github.com/rknightion/genai-otel-bridge/commit/2b2ba3fb9b85c7f0139f81071632e3ffd18e6d52)), closes [#58](https://github.com/rknightion/genai-otel-bridge/issues/58) [#105](https://github.com/rknightion/genai-otel-bridge/issues/105)
* **portkey:** redact signed-URL from download errors and skip oversize JSONL lines ([a962763](https://github.com/rknightion/genai-otel-bridge/commit/a9627639c4802018a1ead28d4c119ccf5938900e)), closes [#34](https://github.com/rknightion/genai-otel-bridge/issues/34) [#35](https://github.com/rknightion/genai-otel-bridge/issues/35)
* repair third-party notices generation ([3451473](https://github.com/rknightion/genai-otel-bridge/commit/3451473571206df2bb4a51da088973f9bef7f805))
* **runtime:** make version observable, fix liveness/self-interval, and correct shutdown+metric docs ([5ba48d7](https://github.com/rknightion/genai-otel-bridge/commit/5ba48d7f3364aeb488ee390c9e29f7cd169c8d18)), closes [#71](https://github.com/rknightion/genai-otel-bridge/issues/71) [#73](https://github.com/rknightion/genai-otel-bridge/issues/73) [#76](https://github.com/rknightion/genai-otel-bridge/issues/76) [#88](https://github.com/rknightion/genai-otel-bridge/issues/88) [#90](https://github.com/rknightion/genai-otel-bridge/issues/90) [#91](https://github.com/rknightion/genai-otel-bridge/issues/91)
* **runtime:** widen upstream histogram, bounded ordered shutdown, and add emit/degraded instruments ([1c940e0](https://github.com/rknightion/genai-otel-bridge/commit/1c940e0842d730e3e807cfa442f75127758687f1)), closes [#121](https://github.com/rknightion/genai-otel-bridge/issues/121) [#129](https://github.com/rknightion/genai-otel-bridge/issues/129)
* **schedule:** correct snapshot catch-up, terminal-halt backoff, backfill-count re-count, and logs budget key ([f79c351](https://github.com/rknightion/genai-otel-bridge/commit/f79c3516558495442ca50ca0da64edce6221cd4a)), closes [#92](https://github.com/rknightion/genai-otel-bridge/issues/92) [#93](https://github.com/rknightion/genai-otel-bridge/issues/93) [#94](https://github.com/rknightion/genai-otel-bridge/issues/94) [#98](https://github.com/rknightion/genai-otel-bridge/issues/98)
* **seo:** clean browser-tab &lt;title&gt; (fleet cosmetic fix) ([0a390df](https://github.com/rknightion/genai-otel-bridge/commit/0a390dfec36da9688e5a321a839f4f28956ef7ae)), closes [#26](https://github.com/rknightion/genai-otel-bridge/issues/26)
* **seo:** clean homepage og:title (fleet cosmetic fix) ([59cdd5f](https://github.com/rknightion/genai-otel-bridge/commit/59cdd5f7acfa699419016a7275a83629c1f03cdb)), closes [#26](https://github.com/rknightion/genai-otel-bridge/issues/26)
* **source:** langsmith/portkey loop correctness, quota+auth taxonomy, and enum validation ([4c75e89](https://github.com/rknightion/genai-otel-bridge/commit/4c75e89c855c6c2f17246cd1bfb32117efac7d9c)), closes [#53](https://github.com/rknightion/genai-otel-bridge/issues/53) [#54](https://github.com/rknightion/genai-otel-bridge/issues/54) [#56](https://github.com/rknightion/genai-otel-bridge/issues/56) [#57](https://github.com/rknightion/genai-otel-bridge/issues/57) [#101](https://github.com/rknightion/genai-otel-bridge/issues/101) [#102](https://github.com/rknightion/genai-otel-bridge/issues/102) [#103](https://github.com/rknightion/genai-otel-bridge/issues/103) [#104](https://github.com/rknightion/genai-otel-bridge/issues/104) [#106](https://github.com/rknightion/genai-otel-bridge/issues/106)
* **source:** source registry/ownership hardening, observability, and signed-URL security ([eae19e6](https://github.com/rknightion/genai-otel-bridge/commit/eae19e6a8bb34f148a62c66d5d685aada3de08bd)), closes [#61](https://github.com/rknightion/genai-otel-bridge/issues/61) [#62](https://github.com/rknightion/genai-otel-bridge/issues/62) [#63](https://github.com/rknightion/genai-otel-bridge/issues/63) [#65](https://github.com/rknightion/genai-otel-bridge/issues/65) [#66](https://github.com/rknightion/genai-otel-bridge/issues/66) [#133](https://github.com/rknightion/genai-otel-bridge/issues/133) [#139](https://github.com/rknightion/genai-otel-bridge/issues/139) [#140](https://github.com/rknightion/genai-otel-bridge/issues/140) [#141](https://github.com/rknightion/genai-otel-bridge/issues/141)
* wire emit-latency + degraded-gauge instruments, validate-config placeholders, redact config-parse secrets ([ae52bcf](https://github.com/rknightion/genai-otel-bridge/commit/ae52bcfc14f13d0659f36163e4d4e7de045d1700)), closes [#60](https://github.com/rknightion/genai-otel-bridge/issues/60) [#111](https://github.com/rknightion/genai-otel-bridge/issues/111) [#112](https://github.com/rknightion/genai-otel-bridge/issues/112) [#120](https://github.com/rknightion/genai-otel-bridge/issues/120)


### Documentation

* add a "Why This Bridge" positioning page ([b240ec0](https://github.com/rknightion/genai-otel-bridge/commit/b240ec0a337995d1a8cf031cafa1284448114fd4))
* add an FAQ ([d3fa3f7](https://github.com/rknightion/genai-otel-bridge/commit/d3fa3f707864dcd6d801578fb7b827ecf4036fd2))
* adopt canonical routing and bounded root rescue ([5466f5e](https://github.com/rknightion/genai-otel-bridge/commit/5466f5eceb25044825c8008d6e47a426d8a9e798))
* adopt the m7kni.io inverted docs model ([fb09f70](https://github.com/rknightion/genai-otel-bridge/commit/fb09f706b85d0283c19bc80c34a81eae7e9c6c4a))
* **agents:** cmd/genai-otel-bridge to AGENTS.md standard ([e710385](https://github.com/rknightion/genai-otel-bridge/commit/e710385f0f51eb94308fddf7f57f211dd93ab38a))
* **agents:** deploy to AGENTS.md standard ([4cdd818](https://github.com/rknightion/genai-otel-bridge/commit/4cdd818a6187846eafc9ff515a4f2b425c2fa344))
* **agents:** drop stale history, cached facts and restated global rules ([61bd6b9](https://github.com/rknightion/genai-otel-bridge/commit/61bd6b97bd6eae6dac23d6473b8505a6ba37aed7))
* **agents:** internal/app to AGENTS.md standard ([00a021f](https://github.com/rknightion/genai-otel-bridge/commit/00a021f06d14c2a7f9ea5e6d823fbe57772725e9))
* **agents:** internal/checkpoint to AGENTS.md standard ([7b3fe3c](https://github.com/rknightion/genai-otel-bridge/commit/7b3fe3c33fc5e5c8f6afce6a904c4f7683ad2dcd))
* **agents:** internal/config to AGENTS.md standard ([0597a7c](https://github.com/rknightion/genai-otel-bridge/commit/0597a7cf56b93ac7d4b3c7ec2e533e57b6a523f2))
* **agents:** internal/coordinate to AGENTS.md standard ([80b83a9](https://github.com/rknightion/genai-otel-bridge/commit/80b83a9961d7f01b7a741b0913a8b81688f73454))
* **agents:** internal/emit to AGENTS.md standard ([b3af6bd](https://github.com/rknightion/genai-otel-bridge/commit/b3af6bd22dd25cb94f89cda2e8048f6f172d1eed))
* **agents:** internal/httpx to AGENTS.md standard ([a3ce514](https://github.com/rknightion/genai-otel-bridge/commit/a3ce514547a70024ad40016bbe5e625bb7e54f33))
* **agents:** internal/model to AGENTS.md standard ([7e6ca46](https://github.com/rknightion/genai-otel-bridge/commit/7e6ca46f5f91c92e057591de247458808df390c7))
* **agents:** internal/schedule to AGENTS.md standard ([f5a4dd9](https://github.com/rknightion/genai-otel-bridge/commit/f5a4dd9484148e43ab1baa008485106003fb6d88))
* **agents:** internal/selfobs to AGENTS.md standard ([6621d27](https://github.com/rknightion/genai-otel-bridge/commit/6621d27e0748862fe94ac7a7792abceca2970716))
* **agents:** internal/source to AGENTS.md standard ([a2974ad](https://github.com/rknightion/genai-otel-bridge/commit/a2974adc604b56cef8c5bdc617d16e2c6ee3da59))
* **agents:** internal/source/langsmith to AGENTS.md standard ([811442e](https://github.com/rknightion/genai-otel-bridge/commit/811442e5373fbd973e0f4041d9a36bb7f65dea16))
* **agents:** internal/source/portkey to AGENTS.md standard ([20f1b89](https://github.com/rknightion/genai-otel-bridge/commit/20f1b89b959ed9f44df5c2a5e1c1744aa545c7ac))
* **agents:** repo root to AGENTS.md standard ([599a711](https://github.com/rknightion/genai-otel-bridge/commit/599a7110c36fe53e6350642c43ac63b8195b09b9))
* **agents:** review fix - cmd heading count and a history-shaped clause ([4b2ade5](https://github.com/rknightion/genai-otel-bridge/commit/4b2ade562407b914a6c308a60837781894b8d6c5))
* **agents:** review fix - name the governance.max_dpm key in internal/schedule ([ce19226](https://github.com/rknightion/genai-otel-bridge/commit/ce1922670deb34bb25b8ee3386c2ef49285545c3))
* **agents:** review fix - restore five portkey identifiers and traps ([dac0265](https://github.com/rknightion/genai-otel-bridge/commit/dac0265f26182ed3248f25b28f0138cb4b3744d7))
* **agents:** review fix - restore four langsmith facts dropped by the lane ([a940fb4](https://github.com/rknightion/genai-otel-bridge/commit/a940fb4d627769b07ac07de0dc684ceae76a7e2c))
* **agents:** review fix - restore internal/selfobs profiling and observer seams ([f18c976](https://github.com/rknightion/genai-otel-bridge/commit/f18c976ae7eff7f8f66e97f3b3dada3a815a386b))
* **agents:** review fix - restore the bare --notes/--plan backlog trap ([19f39d8](https://github.com/rknightion/genai-otel-bridge/commit/19f39d843e5ed1a6c0413905da4837a028594324))
* **agents:** review fix - restore the empty-AllowHosts default-allow trap ([1a43c16](https://github.com/rknightion/genai-otel-bridge/commit/1a43c16358ed503c1676ded803def05730a8ad8e))
* **agents:** review fix - restore the internal/emit partial-success identifiers ([0cf441e](https://github.com/rknightion/genai-otel-bridge/commit/0cf441e12badc7614750303b3ee18e8817f9701b))
* **agents:** review fix - restore the internal/source budget-zero trap and Deps hooks ([0ce9a72](https://github.com/rknightion/genai-otel-bridge/commit/0ce9a725039cef6603e09635f89429642518074c))
* **agents:** review fix - restore three internal/config identifiers ([35d4691](https://github.com/rknightion/genai-otel-bridge/commit/35d4691afe0b55da5edf1c6a7be6832b1f668ba6))
* **agents:** review fix - restore three internal/model wire-format facts ([98dd6ef](https://github.com/rknightion/genai-otel-bridge/commit/98dd6efd543176d73cdffee5d2cfb75dbb7fe9b4))
* **agents:** review fix - restore two internal/checkpoint durability invariants ([56363ee](https://github.com/rknightion/genai-otel-bridge/commit/56363ee933b8069577551806e782eec51c12fa25))
* **agents:** review fix - restore two internal/coordinate traps ([a93295f](https://github.com/rknightion/genai-otel-bridge/commit/a93295f6ae3451ec8f6f9e5d1b8bf359093bb369))
* **agents:** review fix - state the internal/app denylist trap in present tense ([73a29fc](https://github.com/rknightion/genai-otel-bridge/commit/73a29fca1790dca1055f048ff75149a2d09af454))
* align recovery contracts and compaction evidence ([b64866b](https://github.com/rknightion/genai-otel-bridge/commit/b64866be9049075fd44cd1ee28a7de022409f49e))
* **assets:** replace the social card with one for this project ([49bbb64](https://github.com/rknightion/genai-otel-bridge/commit/49bbb642ec494d82301e8431662402f5d6f9b78d))
* **backlog:** complete Go 1.27 upgrade ([faf09a4](https://github.com/rknightion/genai-otel-bridge/commit/faf09a4c4f2838704ca8aa64a1d814386cf01764))
* **backlog:** sync fan-out protocol — CodeRabbit review gate ([0169d5c](https://github.com/rknightion/genai-otel-bridge/commit/0169d5c6f0fafcc0c0f6d07026b8a91a5b1dfaf6))
* **backlog:** sync fan-out protocol — success criteria vs write authority ([8bbf24a](https://github.com/rknightion/genai-otel-bridge/commit/8bbf24aa4adaffdcbd52203e3dce014572bacfbc))
* correct pervasive doc/comment drift against current code ([c67e422](https://github.com/rknightion/genai-otel-bridge/commit/c67e422392e6354d2d0817ba130d8fcab47fee31)), closes [#37](https://github.com/rknightion/genai-otel-bridge/issues/37) [#42](https://github.com/rknightion/genai-otel-bridge/issues/42) [#43](https://github.com/rknightion/genai-otel-bridge/issues/43) [#44](https://github.com/rknightion/genai-otel-bridge/issues/44) [#48](https://github.com/rknightion/genai-otel-bridge/issues/48) [#55](https://github.com/rknightion/genai-otel-bridge/issues/55) [#68](https://github.com/rknightion/genai-otel-bridge/issues/68) [#77](https://github.com/rknightion/genai-otel-bridge/issues/77) [#78](https://github.com/rknightion/genai-otel-bridge/issues/78) [#79](https://github.com/rknightion/genai-otel-bridge/issues/79) [#83](https://github.com/rknightion/genai-otel-bridge/issues/83) [#89](https://github.com/rknightion/genai-otel-bridge/issues/89) [#100](https://github.com/rknightion/genai-otel-bridge/issues/100)
* document native histogram aggregation ([ace1329](https://github.com/rknightion/genai-otel-bridge/commit/ace1329b4bb6c65a6e30b56127f1a90f3f5aac4a))
* document proxy DNS rebinding residual ([db23fbc](https://github.com/rknightion/genai-otel-bridge/commit/db23fbcbd8bcca74dc7276cf9cfe210c0a055e5a))
* drop the unused MathJax and ES6 polyfill CDN scripts ([7bb7e98](https://github.com/rknightion/genai-otel-bridge/commit/7bb7e98d5c1613f10f75f105efb747add406aad5))
* fix config-accuracy errors found in final review ([62ac033](https://github.com/rknightion/genai-otel-bridge/commit/62ac03333c0e9ff8860f6b626253b86ff13fe465))
* **geo:** content-shape pass for LLM/search retrievability ([9eb656f](https://github.com/rknightion/genai-otel-bridge/commit/9eb656fea06b14deed59427d62f8b7629ba80dfc))
* improve search result descriptions ([c09b76f](https://github.com/rknightion/genai-otel-bridge/commit/c09b76f006add2dab76139d1f1aed5fdee71aa69))
* **loop:** adopt the lean LOOP.md and point at the loop contract ([b2003ca](https://github.com/rknightion/genai-otel-bridge/commit/b2003ca0505e6decd028ed8cc53703c06736935d))
* publish canonical agent documents ([ee3a079](https://github.com/rknightion/genai-otel-bridge/commit/ee3a0793f6c494b9c95b014c90c1b8f44df3766f))
* publish canonical agent documents ([5fe8412](https://github.com/rknightion/genai-otel-bridge/commit/5fe8412002a822b09d49e5fafb992df5b52b6a4f))
* publish canonical agent documents ([10a9ced](https://github.com/rknightion/genai-otel-bridge/commit/10a9cedfdc23ea7ded1e312f2475b291f268edb2))
* publish canonical agent documents ([c51ed7d](https://github.com/rknightion/genai-otel-bridge/commit/c51ed7dd1ac992a5bf48d7501e5f28f799466820))
* publish canonical agent documents ([0db380f](https://github.com/rknightion/genai-otel-bridge/commit/0db380faca944faa2f70b5d140c677e815f6bf28))
* publish canonical agent documents ([2218060](https://github.com/rknightion/genai-otel-bridge/commit/2218060fc0e34bb5e11ed9e95133303ac85d1c5d))
* publish canonical agent documents ([5fefe40](https://github.com/rknightion/genai-otel-bridge/commit/5fefe40ea7f0137fed2ae6e6c209a8c05d25df86))
* publish canonical agent documents ([c990e2a](https://github.com/rknightion/genai-otel-bridge/commit/c990e2a3c3c7749caac085d504c4fcccf220afe0))
* publish canonical agent documents ([f96b4b5](https://github.com/rknightion/genai-otel-bridge/commit/f96b4b557e27af355233c89646ba4cb6a8310b6b))
* publish canonical agent documents ([44f1e52](https://github.com/rknightion/genai-otel-bridge/commit/44f1e52977c2633875e9aff06fac6d4acdc1e1e9))
* publish canonical agent documents ([568f401](https://github.com/rknightion/genai-otel-bridge/commit/568f401fc39763c612e4b33dbe7d3547e2a4135a))
* publish canonical agent documents ([7dc1744](https://github.com/rknightion/genai-otel-bridge/commit/7dc17446970315038b6ee96518b75ab9bb5ecc8a))
* publish canonical agent documents ([a597d81](https://github.com/rknightion/genai-otel-bridge/commit/a597d819e0a89a77513835305e04158b903505cf))
* publish canonical agent documents ([136ec9f](https://github.com/rknightion/genai-otel-bridge/commit/136ec9f2e5b97d1a2668e8473c791718765f567c))
* publish canonical agent documents ([17f67b3](https://github.com/rknightion/genai-otel-bridge/commit/17f67b33755fe99d88fa9b8548520524a5e1d32d))
* publish canonical agent documents ([d385e32](https://github.com/rknightion/genai-otel-bridge/commit/d385e326a888da0781a6c85e3e180be61b6833f9))
* publish canonical agent documents ([20c7d06](https://github.com/rknightion/genai-otel-bridge/commit/20c7d065199d1c112dea5c84ec4204e38a01e546))
* publish canonical agent documents ([0ad25fa](https://github.com/rknightion/genai-otel-bridge/commit/0ad25fa3f4fd2b62e60efa10ff13fce4b07e50df))
* publish canonical agent documents ([d2fee90](https://github.com/rknightion/genai-otel-bridge/commit/d2fee90effc677cf109ea0676fa5e54ba9a93f0a))
* publish canonical agent documents ([e4f7c21](https://github.com/rknightion/genai-otel-bridge/commit/e4f7c2150b9d45ba239601829b3cb8cb74baf4ec))
* publish canonical agent documents ([db77a5f](https://github.com/rknightion/genai-otel-bridge/commit/db77a5f808d894f1702f78ae7d84bc022b08c103))
* publish canonical agent documents ([5177675](https://github.com/rknightion/genai-otel-bridge/commit/517767566776a04188cd4290a805e0c219e37772))
* publish canonical agent documents ([a002a70](https://github.com/rknightion/genai-otel-bridge/commit/a002a708e8a8ed2b178adb8d4f0c270ec27e2dba))
* publish canonical agent documents ([2f3e4b0](https://github.com/rknightion/genai-otel-bridge/commit/2f3e4b091f5a6792411d21b7ab0813f649b28ab5))
* publish canonical agent documents ([698a7ed](https://github.com/rknightion/genai-otel-bridge/commit/698a7edab86a80456ada3b9b073f2cf7ea9792c7))
* publish canonical agent documents ([f26106e](https://github.com/rknightion/genai-otel-bridge/commit/f26106e362fc14df21610da81416e4d34672b411))
* publish canonical agent documents ([a507bc2](https://github.com/rknightion/genai-otel-bridge/commit/a507bc21857d78debef9eace6b102244a42f1e1d))
* publish canonical agent documents ([952c621](https://github.com/rknightion/genai-otel-bridge/commit/952c621a8dd67c2e5345977b8acbb6ff4b65caa3))
* publish canonical agent documents ([b9bf2f9](https://github.com/rknightion/genai-otel-bridge/commit/b9bf2f90116720a52298485f46fff7b4dc4cd918))
* publish canonical agent documents ([f77d241](https://github.com/rknightion/genai-otel-bridge/commit/f77d241a53324996d589f920575ebf1c426cef8c))
* publish canonical agent documents ([67ecac3](https://github.com/rknightion/genai-otel-bridge/commit/67ecac39b8023e69e47ad8ef814d07425a920a01))
* publish canonical agent documents ([72fb02b](https://github.com/rknightion/genai-otel-bridge/commit/72fb02be7d996c06521e02eeda5bebfbd3d8c607))
* publish canonical agent documents ([4b1dc3c](https://github.com/rknightion/genai-otel-bridge/commit/4b1dc3c6b3a163da81217b04e101b42d142376c0))
* publish canonical agent documents ([9d72109](https://github.com/rknightion/genai-otel-bridge/commit/9d72109a92cd13096d3348ce854660decc932dda))
* publish canonical agent documents ([aa6bd9d](https://github.com/rknightion/genai-otel-bridge/commit/aa6bd9d194339f3a07a9c3bbfbd9a3a7b8991cb4))
* publish canonical agent documents ([fb0dd92](https://github.com/rknightion/genai-otel-bridge/commit/fb0dd92993d06650a88be960f3bf8f3e89dfeb4e))
* publish canonical agent documents ([ab552e2](https://github.com/rknightion/genai-otel-bridge/commit/ab552e20d138b56ca3aed4a9fff1ee81cbaabc3a))
* publish canonical agent documents ([373fa3e](https://github.com/rknightion/genai-otel-bridge/commit/373fa3ea2f9b853ffd01ebdbe0b0f11115b50f4a))
* publish canonical agent documents ([d73aeea](https://github.com/rknightion/genai-otel-bridge/commit/d73aeea04f4147720adbcf017e7891e856d2dc9f))
* publish canonical agent documents ([306615e](https://github.com/rknightion/genai-otel-bridge/commit/306615e75467de8ecb605567fc36a17e2a04b666))
* publish canonical agent documents ([a86961e](https://github.com/rknightion/genai-otel-bridge/commit/a86961eb54b9475f577995d95ef9c7c896b45f3e))
* publish canonical agent documents ([cdc93d8](https://github.com/rknightion/genai-otel-bridge/commit/cdc93d8908ba73a184783de6d8f62828af14c9b6))
* publish canonical agent documents ([8037495](https://github.com/rknightion/genai-otel-bridge/commit/80374958533bd9d5667c0bec7dc023f61b53e523))
* publish canonical agent documents ([4e163a4](https://github.com/rknightion/genai-otel-bridge/commit/4e163a49822943a1de9f63c3c80beb5bb4e09979))
* publish canonical agent documents ([785833f](https://github.com/rknightion/genai-otel-bridge/commit/785833f628cec28059e7879a73b8a730ab16f0bc))
* publish public Backlog workspace ([9eacd14](https://github.com/rknightion/genai-otel-bridge/commit/9eacd14e2ca80bd779f5a0ffd922f31b2b77e2d8))
* re-import fan-out protocol (context-cost rules) ([c87452f](https://github.com/rknightion/genai-otel-bridge/commit/c87452f94e0b7018cda720c4c0d815c26ad49170))
* re-import the fan-out protocol at c1e6cb0 ([089f06d](https://github.com/rknightion/genai-otel-bridge/commit/089f06d6bea0b67958b81a74e8be9127cef5e72c))
* re-render the fan-out protocol from agent-docs ([af2fe7a](https://github.com/rknightion/genai-otel-bridge/commit/af2fe7a785b0058a5cc796f0c7f363be454bf27e))
* re-render the fan-out protocol from agent-docs 711db6c ([b9a5b78](https://github.com/rknightion/genai-otel-bridge/commit/b9a5b783897ded4fb163ffa985577456bb94b854))
* re-render the fan-out protocol from agent-docs b0d76d8 ([9bff53c](https://github.com/rknightion/genai-otel-bridge/commit/9bff53c6f2a6be52ea78d0a73d2c647189c72ef7))
* **readme:** lead with what the project is ([07c2973](https://github.com/rknightion/genai-otel-bridge/commit/07c2973b6984aeb859e8ea6ff811420ae3d2de6f))
* reconcile observability design records ([a57fcca](https://github.com/rknightion/genai-otel-bridge/commit/a57fcca06766c6a7c572a0da1b4353dd498ac70c))
* record self-APM span coverage ([25dce38](https://github.com/rknightion/genai-otel-bridge/commit/25dce388af4aadaa4927053780aef85def5b1bd0))
* record that [#165](https://github.com/rknightion/genai-otel-bridge/issues/165) was deleted too, not just the closed set ([6c699d4](https://github.com/rknightion/genai-otel-bridge/commit/6c699d40415561057f13b3de4c95b1ef33e23dac))
* remove stale wiring comments ([200bc97](https://github.com/rknightion/genai-otel-bridge/commit/200bc9737e20bfe5967c4e4a8bf979d889ef1e05))
* scaffold zensical site + dispatch workflow for m7kni.io hub ([2736648](https://github.com/rknightion/genai-otel-bridge/commit/2736648ebe67a628cf8b969964c0f307b67b1633))
* sync agent-docs, a wave's launch message is a file not a chat block ([ed61986](https://github.com/rknightion/genai-otel-bridge/commit/ed619869977f472df83ea5554967f4f56e1eed06))
* sync approved fan-out scheduling and route verification ([f5b20ae](https://github.com/rknightion/genai-otel-bridge/commit/f5b20ae07844896d8e5b6d9c68fb869a50912a32))
* sync Astra routing and default wave reports to files ([180877e](https://github.com/rknightion/genai-otel-bridge/commit/180877ed3b9115e4fe6b786a4c3e2ee4b01dc8c0))
* sync authorised Astra root judgement ([734c529](https://github.com/rknightion/genai-otel-bridge/commit/734c529141befc5ce3be5507aa24f14062f58733))
* sync authorised Astra root judgement ([938fe57](https://github.com/rknightion/genai-otel-bridge/commit/938fe573fe1749bce143e17fc6ca6b21cf054cf8))
* sync cost-aware fan-out routing and prompt guidance ([59c572e](https://github.com/rknightion/genai-otel-bridge/commit/59c572e5901c1a58cbb0c796e40a53ac48ebddea))
* sync fan-out async decision-only guidance ([14faaf7](https://github.com/rknightion/genai-otel-bridge/commit/14faaf74b71364a9fc37475260668e3bb78a4ae6))
* sync fan-out protocol from agent-docs ad7abd2 ([7b0f1f6](https://github.com/rknightion/genai-otel-bridge/commit/7b0f1f6c3d51c7f33248af6ae6473473507e26d8))
* sync fan-out protocol, delegated root authority for unattended runs ([085a11b](https://github.com/rknightion/genai-otel-bridge/commit/085a11bd4bc3e0b775c71c9faeaf504fc211db6c))
* sync fan-out protocol, explicit add does not bound the commit ([8c8c625](https://github.com/rknightion/genai-otel-bridge/commit/8c8c6250ada5c07e917bf352827fe5146ede3f28))
* sync fixed Astra low orchestration and rescue routing ([5ea0fa5](https://github.com/rknightion/genai-otel-bridge/commit/5ea0fa5c11d2ab950538113bb08eec8e9397acf0))
* sync nineteen-worker Codex fan-out guidance ([fcd4303](https://github.com/rknightion/genai-otel-bridge/commit/fcd4303b6b83cd759846375b3a1a21e015154f02))
* sync optional Astra fan-out routing and run contracts ([dfa09c3](https://github.com/rknightion/genai-otel-bridge/commit/dfa09c309c337f845f9da8203ca3e675b1d88612))
* sync polling and integration contracts ([b49031b](https://github.com/rknightion/genai-otel-bridge/commit/b49031b94f6904f338c6a2fd4f0263d5f866098f))
* sync root async question policy ([80dba3b](https://github.com/rknightion/genai-otel-bridge/commit/80dba3bb20da5d44e55015541a7dc9d0f47259be))
* sync same-session fan-out recovery contract ([80e427c](https://github.com/rknightion/genai-otel-bridge/commit/80e427c3307c1b8aa5bd1565bd5ccca9a19c057c))
* sync wave orchestration and existing-root contracts ([7f142a9](https://github.com/rknightion/genai-otel-bridge/commit/7f142a9841c7c8b70b557839b98be3cde6ff8a47))
* sync wave reliability and worktree contracts ([6401407](https://github.com/rknightion/genai-otel-bridge/commit/64014073065665cdf9b37a7778673a316b68d9f1))
* sync wave-root stage authority and lab-Mac GUI gate ([dc027ae](https://github.com/rknightion/genai-otel-bridge/commit/dc027ae3e25ea4ec4367e1501d2bb519f7fb4b81))
* **tracker:** align canonical fan-out protocol ([ae2b167](https://github.com/rknightion/genai-otel-bridge/commit/ae2b167783a9f799ea199c683006aa5b1d9cb4fb))
* **tracker:** correct the canonical owner in the rendered header ([0d417b2](https://github.com/rknightion/genai-otel-bridge/commit/0d417b24a8dde544c84d586a856107798abcc037))
* **tracker:** re-import the fan-out protocol from canonical ([414d743](https://github.com/rknightion/genai-otel-bridge/commit/414d7436c83b0aa060e1b1dd263fe045cc0f87bf))
* **tracker:** render agent documents from the canonical source ([88f1beb](https://github.com/rknightion/genai-otel-bridge/commit/88f1bebe3815b9bf3e2aaa3cad36218902919a19))
* write full user-documentation page set ([79c83a9](https://github.com/rknightion/genai-otel-bridge/commit/79c83a9e01d61c6014e752c786dea3d652f76416))


### Build & CI

* add auto-rc, arm-automerge and ghcr-cleanup ([64467f0](https://github.com/rknightion/genai-otel-bridge/commit/64467f08eb2e4060fab6152c67acbfcf62919a2c))
* add hadolint + trivy Docker security scans ([2c8dc84](https://github.com/rknightion/genai-otel-bridge/commit/2c8dc840536ecf13c64a44b18a4a249498328c74))
* add OpenSSF Scorecard via shared reusable workflow ([8578368](https://github.com/rknightion/genai-otel-bridge/commit/8578368526873463c6c27f41f572da00182f48fb))
* add Snyk -&gt; Snyk Cloud monitor (SCA/SAST/IaC/container) ([5113e36](https://github.com/rknightion/genai-otel-bridge/commit/5113e36029c7ac8c96ad94d0f954ec05d74ed2a7))
* adopt shared rknightion/.github reusable security workflows ([25fbdb3](https://github.com/rknightion/genai-otel-bridge/commit/25fbdb3a9a413707bc35ef164534c384f658927c))
* auto-assign maintainer on new issues (notify by email) ([a919c0f](https://github.com/rknightion/genai-otel-bridge/commit/a919c0f0c2c3828a531974c5b5837b39eb117c61))
* **auto-rc:** trigger on CI completion instead of push ([4f8f795](https://github.com/rknightion/genai-otel-bridge/commit/4f8f795ac63a0515e9eb75631c4a88b1a1d2f5ce))
* build + publish edge :main image + snapshot chart on push to main ([3cbf760](https://github.com/rknightion/genai-otel-bridge/commit/3cbf7605a19a8dd9cecbdbe9f25640ee2cc3de21))
* bump shared rknightion reusables to v1.3.1 ([ecaab65](https://github.com/rknightion/genai-otel-bridge/commit/ecaab6537b543bc7789f7d3048fcb79bc71fa922))
* bump the broker-token action pin ([7567fb6](https://github.com/rknightion/genai-otel-bridge/commit/7567fb69e94495a007ca3a2ea75479783584e265))
* **codacy:** add local analysis config + Cloud file exclusions ([2959c88](https://github.com/rknightion/genai-otel-bridge/commit/2959c883a012f7e85b45c6f3a2ddd45544d3c5b0))
* docs-sync and grafana-sync targets moved to the m7kni org ([e8cacf2](https://github.com/rknightion/genai-otel-bridge/commit/e8cacf20c6d45f194b95c4421d7c0203b577959b))
* drop CodeQL pull_request trigger to trim Actions fan-out ([8e6fcd9](https://github.com/rknightion/genai-otel-bridge/commit/8e6fcd9dc341f5d658b361cec434a2d64a29d72b))
* force module mode and align make-gate lint with CI ([db30ea0](https://github.com/rknightion/genai-otel-bridge/commit/db30ea090c371954cf0d79fc8ce4932c20926097))
* grant checks:read to release-please's publish call to fix startup_failure ([ef6c318](https://github.com/rknightion/genai-otel-bridge/commit/ef6c3184c5aa99b2e14451658982b1f4ade27250)), closes [#149](https://github.com/rknightion/genai-otel-bridge/issues/149)
* **helm:** validate the rendered chart against the Kubernetes API schemas ([64eb9ac](https://github.com/rknightion/genai-otel-bridge/commit/64eb9ac472872004c886875d9d886f5714192679))
* open Renovate PRs by counting internal checks as success ([91c65f2](https://github.com/rknightion/genai-otel-bridge/commit/91c65f20591297eda192535a8efe9f3f4797ce22))
* open the release-please PR under a PAT so CI runs without manual approval ([f85574d](https://github.com/rknightion/genai-otel-bridge/commit/f85574d00933cf442ff2f62e46a5dff606f4646f))
* pin shared rknightion reusables to v1.0.0 ([ba573e7](https://github.com/rknightion/genai-otel-bridge/commit/ba573e748a7b7afae7bec9e159a3d8a9fe278403))
* publish image + Helm chart via shared container-publish reusable ([5e59ce5](https://github.com/rknightion/genai-otel-bridge/commit/5e59ce5098a2981baac7b79d2822846aa7646a3a))
* reference rknightion/.github reusables [@main](https://github.com/main) (unpin from digest) ([302ec29](https://github.com/rknightion/genai-otel-bridge/commit/302ec2923f9a1e811b3025ab74f0b080628e61f4))
* remove claude issue-triage workflow ([a465421](https://github.com/rknightion/genai-otel-bridge/commit/a46542173af9e5ce827643d2a9786ed7bc7b485a))
* remove hygiene-fork-backstop (pull_request_target) workflow ([f969458](https://github.com/rknightion/genai-otel-bridge/commit/f96945828b5fd3030ea32aee9028a31d6a7a5bad))
* remove notify-maintainer-on-new-issue workflow ([4470235](https://github.com/rknightion/genai-otel-bridge/commit/4470235cc3ab5eb59bbc7d427b4a9612cd8b41ba))
* **renovate:** remove local pr limits + minimumReleaseAge pin ([ba1c3b3](https://github.com/rknightion/genai-otel-bridge/commit/ba1c3b337c90708ecdeb655001703fde1ce0edcf))
* repin the release-automation reusables to v1.8.0 ([888876c](https://github.com/rknightion/genai-otel-bridge/commit/888876c5eb99756e28bd4160081f70f396cdfbb8))
* repin the shared reusables to v1.18.1 ([7a63147](https://github.com/rknightion/genai-otel-bridge/commit/7a63147252df35e50d26fb7200d3048cd520cc3e))
* report Go test coverage to Codacy ([a90ede4](https://github.com/rknightion/genai-otel-bridge/commit/a90ede4d506b77b3acba4687b0966cd4fff4489e))
* resolve actionlint/shellcheck + zizmor workflow findings ([437450d](https://github.com/rknightion/genai-otel-bridge/commit/437450d475907481212110fc57a9228bd2f1921a))
* sha256-verify third-party tool downloads and add a fork-PR hygiene backstop ([4872de5](https://github.com/rknightion/genai-otel-bridge/commit/4872de5215539991c32195f2cc4e763b241a8b5f)), closes [#59](https://github.com/rknightion/genai-otel-bridge/issues/59) [#108](https://github.com/rknightion/genai-otel-bridge/issues/108)
* tune ci.yml — CI concurrency hygiene ([1ed5129](https://github.com/rknightion/genai-otel-bridge/commit/1ed51291be62716c93b9574c06302752ddb580aa))
* upgrade to Go 1.27 ([f1ab1a3](https://github.com/rknightion/genai-otel-bridge/commit/f1ab1a3ff24683cd179ceae7fbd951a69067ebbb))
* use Codacy account token for coverage upload ([2b02c4d](https://github.com/rknightion/genai-otel-bridge/commit/2b02c4da016f1e39cb2696a1dcce71e30ea12536))

## [3.0.1](https://github.com/rknightion/genai-otel-bridge/compare/v3.0.0...v3.0.1) (2026-06-26)


### Bug Fixes

* force release-please generic updater on Chart.yaml; add workflow_dispatch ([3050d0b](https://github.com/rknightion/genai-otel-bridge/commit/3050d0bda9c1a104600bc85f741ecb8d892d7481))


### Documentation

* repo is public + main requires ci-success (admin bypass) ([f2b88e2](https://github.com/rknightion/genai-otel-bridge/commit/f2b88e24e90df60af064a037629452ad254c12dd))


### Build & CI

* add hybrid issue-triage (no-tools AI analysis + deterministic apply) ([98cc6a0](https://github.com/rknightion/genai-otel-bridge/commit/98cc6a0dcf2f23883eaeee51cb3e74059b5805ca))
* automate releases with release-please (changelog + GitHub Releases + chart bump) ([d5c84f1](https://github.com/rknightion/genai-otel-bridge/commit/d5c84f1d6f563aeb16a6a3bdd2c2c1338f06642c))
* parallelize CI matrix + add ci-success gate; enable Renovate automerge ([fd6a293](https://github.com/rknightion/genai-otel-bridge/commit/fd6a29352e7c3bf39e04dd2c20f7042433977a63))
* wire release-please config, workflows, and chart bump ([98db168](https://github.com/rknightion/genai-otel-bridge/commit/98db1681116894919db0d4530df5d7e05d1b5f8a))

## [3.0.0] - 2026-06-26

### Build & CI
- Harden GitHub Actions workflow (zizmor)
- Enforce the forbidden-words guard in CI via FORBIDDEN_WORDS_PATTERN
- Strengthen leak detection — credential shapes, gitleaks, fix silent grep bug

### Refactor
- Unify project naming as genai-otel-bridge (retire "decant")
## [2.1.1] - 2026-06-25

### Bug Fixes
- Empty-array-safe PRIVATE_NAMES expansion (bash 3.2 + set -u)
- Example image -> ghcr.io/rknightion/genai-otel-bridge:latest (GHCR has no :main)
- Log in to the registry host, not host/namespace (GHCR support)
## [2.1.0] - 2026-06-25

### Build & CI
- Disable tag-triggered auto-promotion (freeze customer promotion during rename)
- Narrow .github exclude to workflows/ so issue+PR templates promote
- Publish image + chart to GHCR from the public repo on v* tags

### Documentation
- Add OSS governance files + README quickstart
- Sanitize root CLAUDE.md + put CLAUDE.md on the public surface

### Features
- Add 'genai-otel-bridge -validate-config' for secret-free config/overlay validation

### Refactor
- Rename make-aip-oi-secret.sh -> make-genai-otel-bridge-secret.sh
- Genericize EKS example, move onto the public surface
- Extract customer delivery artifacts out of the product repo
## [2.0.0] - 2026-06-25

### Dependencies
- Optimise renovate config for vendored go + conventional commits

### Refactor
- Rename project to genai-otel-bridge, artifacts to genai-otel-bridge
## [1.5.0] - 2026-06-24

### Bug Fixes
- Correct alert state enum OK -> Ok

### Documentation
- Correct GS1 promote-lists to live indexed sets
- Document v2 dashboard, dynamic thresholds, 11-alert set
- Note langsmith product rules + per-bucket-gauge staleness gotcha
- Record late-data investigation (§11) + revision-age instrumentation

### Features
- Add self-relative staleness recording rules
- Self-relative PollerStale + 7 new self-obs alerts
- Rebuild self-obs dashboard as v2 tabs + dynamic layout
- Add LangSmith product recording rules
- Instrument bucket-revision lateness (age histogram)
- Add bucket-revision lateness panel (age p50/p95)
- Map native top-level trace_id field to OTLP trace_id
## [1.4.0] - 2026-06-24

### Bug Fixes
- Gofmt config.go alignment + test stamper functions to satisfy unused lint

### Documentation
- Document portkey api_key_use_cases per-key labelling
- Tighten api_key_use_case slug-rule wording (run-collapse)

### Features
- Lift metadata correlation_id into logs (record attr + OTLP trace_id)
- Add api_key_use_cases to Portkey SourceConfig
- SlugifyUseCase label normaliser
- ResolveUseCases validation + use-case stampers
- Allow-list api_key_use_case (+ app golden union)
- Analytics N internal filtered passes + api_key_use_case stamp
- Groups N internal filtered passes + api_key_use_case stamp
- Logs_export per-use-case fan-out + record-tier api_key_use_case
- Surface portkey api_key_use_cases example

### Testing
- Analytics use-case stamp + api_key_ids filter e2e
- Logs export api_key_ids filter body + record stamp
- ValidateOwnership passes with api_key_use_cases (M7 regression guard)
## Earlier releases

All notable changes to genai-otel-bridge. Subsequent releases are generated from Conventional Commits.

## [1.3.1] - 2026-06-23

### Bug Fixes

- Track released version in appVersion + auto-stamp on changelog

## [1.3.0] - 2026-06-23

### Features

- Notebook-parity analytics — token_type split, latency avg, api_key_ids filter

## [1.2.3] - 2026-06-23

### Bug Fixes

- Rebuild wrong-arch cached tools-e2e binaries (helm/k3d/kubectl)

## [1.2.2] - 2026-06-23

### Bug Fixes

- Pin gate jobs to arm64 + rebuild wrong-arch cached tools

## [1.2.1] - 2026-06-23

### Bug Fixes

- Record last_success on the logs emit path (health coverage for logs loops)
- Pull golang builder base via mirror.gcr.io to dodge Docker Hub rate limits

## [1.2.0] - 2026-06-23

### Bug Fixes

- Allow product OTLP egress to in-cluster Alloy on 4318
- Make self-obs health stats self-contained (not recording-rule dependent)
- Correct scrape_healthy bool + add poller-down/auth self-obs alerts

### Documentation

- Document the self-obs poller-health alerts

### Features

- Add genai-otel-bridge self-observability dashboard (v2, self-obs role)
- Stamp a `source` record attribute on product logs (portkey/langsmith)

## [1.1.1] - 2026-06-23

### Bug Fixes

- Recover logs_export from a lost-ack /start instead of wedging on AB01
- Deploy poller into the grafana-poller namespace (ESO SA alignment)

### Documentation

- Align dev overlay with renamed langsmith-poller secret
- Consume existing shared portkey/langsmith secrets

### Features

- Route product telemetry through in-cluster Alloy; enable self traces + profiles

## [1.1.0] - 2026-06-23

### Features

- Add gated ESO SecretStore/ExternalSecret + runtimeEnv to deploy/helm

## [1.0.3] - 2026-06-23

### Build & CI

- **Scope the deploy jobs to the `dev` environment** so the environment-scoped registry/OIDC
  configuration resolves at build time (the image build/push + GitOps sync jobs now declare
  `environment: dev`, matching the rest of the estate).

## [1.0.2] - 2026-06-23

### Build & CI

- **Parallelised the CI gate** — its steps (build, vet, lint, unit test, race, acceptance, envtest,
  helm-lint) now run as concurrent jobs rather than one sequential run, cutting wall-clock to roughly the
  slowest single step. All steps still block the image publish.

## [1.0.1] - 2026-06-23

### Build & CI

- **Delivery pipeline** — the CI now builds the container image and pushes it to the configured
  registry, then syncs the Helm chart into the GitOps deployment repo and pins the released image tag.
- **Kaniko build path** (`Dockerfile.kaniko`) — a BuildKit-free Dockerfile for daemonless CI builders
  (native single-arch build).
- The image is tagged with both the deployment-tracking tag and the `vX.Y.Z` release tag.

## [1.0.0] - 2026-06-23

Initial release.

genai-otel-bridge is a vendor-neutral integrator that polls AI-platform APIs (LLM gateways such as Portkey,
evaluation platforms such as LangSmith) and emits operational telemetry to Grafana Cloud as OTLP
metrics and logs.

### Features

- **Portkey source** — `analytics` + `groups` → OTLP metrics; `logs_export` → OTLP logs.
- **LangSmith source** — `sessions`/eval → OTLP metrics; `runs` → a content-free OTLP log index.
- **Content-free by design** — never requests prompt/response bodies; an outbound field allow/deny-list
  governs every emitted field, enforced as a release gate.
- **Highly available** — leader-elected single-emit; monotonic, lease-epoch-fenced checkpointing;
  conditional gap-free emit within source retention plus the sink accept window.
- **Deterministic OTLP** — hand-encoded, byte-identical re-emit (the precondition for sink idempotency).
- **Operationally honest** — every polling/emit gap or skipped sample is an alertable signal, never silent.
- **Configurable governance** — content allow/deny-list and per-metric cardinality guard; durability
  tuning sized to the Grafana Cloud out-of-order / too-old accept windows.
- **Self-observing** — own metrics + logs (distinct resource identity), optional self-profiling and
  self-tracing.
- **Hardened Helm chart** — non-root, default-deny network policy, PDB, least-privilege RBAC.

Licensed under AGPL-3.0-only.
