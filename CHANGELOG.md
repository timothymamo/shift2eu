# Changelog

## [0.21.3](https://github.com/timothymamo/shift2eu/compare/v0.21.2...v0.21.3) (2027-01-01)


### Bug Fixes

* **audit:** accept the runner's extracted/ layout, test the bwrap guard, tidy the scanners ([#1097](https://github.com/timothymamo/shift2eu/issues/1097), [#1095](https://github.com/timothymamo/shift2eu/issues/1095), [#1096](https://github.com/timothymamo/shift2eu/issues/1096)) ([#1098](https://github.com/timothymamo/shift2eu/issues/1098)) ([e5d6b7c](https://github.com/timothymamo/shift2eu/commit/e5d6b7c9f05edbf74b1d3ffeace423dc7cbb7eb8))
* **deps:** update module github.com/chromedp/cdproto to v0.162.7 ([#1088](https://github.com/timothymamo/shift2eu/issues/1088)) ([a1f151d](https://github.com/timothymamo/shift2eu/commit/a1f151d1981c06fde38f3ba96f2f3e2b61b6ac4a))
* **deps:** update module github.com/chromedp/cdproto to v0.162.8 ([#1104](https://github.com/timothymamo/shift2eu/issues/1104)) ([c54422e](https://github.com/timothymamo/shift2eu/commit/c54422e5458578870afaeda73d8a3d8eff6e94ab))
* **deps:** update module github.com/chromedp/chromedp to v0.25.0 ([#1100](https://github.com/timothymamo/shift2eu/issues/1100)) ([e2c4e8c](https://github.com/timothymamo/shift2eu/commit/e2c4e8cbe19871276ac176f9a037fa403eea8769))

## [0.21.2](https://github.com/timothymamo/shift2eu/compare/v0.21.1...v0.21.2) (2026-12-21)


### Bug Fixes

* **agents:** give the auditor role the reviewer's data-not-instructions and origin/main rules ([#1068](https://github.com/timothymamo/shift2eu/issues/1068)) ([ffae4f3](https://github.com/timothymamo/shift2eu/commit/ffae4f39cb3f8b60183ae074b42e70c3766ae7af))

## [0.21.1](https://github.com/timothymamo/shift2eu/compare/v0.21.0...v0.21.1) (2026-12-16)


### Bug Fixes

* **agents:** stop the pi refusal lists refusing five read-only commands ([#1032](https://github.com/timothymamo/shift2eu/issues/1032)) ([#1034](https://github.com/timothymamo/shift2eu/issues/1034)) ([6814491](https://github.com/timothymamo/shift2eu/commit/681449186b91acd16de69528fec7635f5dbd7d45))

## [0.21.0](https://github.com/timothymamo/shift2eu/compare/v0.20.0...v0.21.0) (2026-12-16)


### Features

* **pdfreport:** PDF/UA-1, embedded subset fonts and XMP metadata (PRD [#891](https://github.com/timothymamo/shift2eu/issues/891) milestone 3) ([#1017](https://github.com/timothymamo/shift2eu/issues/1017)) ([44e8467](https://github.com/timothymamo/shift2eu/commit/44e8467e55a10e6a9debf948476b5066e900250b))
* **pdfreport:** tag the PDF report (PRD [#891](https://github.com/timothymamo/shift2eu/issues/891) milestone 2) ([#1008](https://github.com/timothymamo/shift2eu/issues/1008)) ([3b8747b](https://github.com/timothymamo/shift2eu/commit/3b8747b9ef4f918bbe58fccf250cb3f6396da135))
* **pdfua:** validate the PDF report with a pinned veraPDF (PRD [#891](https://github.com/timothymamo/shift2eu/issues/891) milestone 1) ([#1003](https://github.com/timothymamo/shift2eu/issues/1003)) ([0ab9039](https://github.com/timothymamo/shift2eu/commit/0ab90397f5ad71b1334abe470b6898157e57daa9))


### Bug Fixes

* **agents:** narrow the web allows and guard the repository git config ([#994](https://github.com/timothymamo/shift2eu/issues/994), [#999](https://github.com/timothymamo/shift2eu/issues/999)) ([#1004](https://github.com/timothymamo/shift2eu/issues/1004)) ([62220ba](https://github.com/timothymamo/shift2eu/commit/62220ba32f100d46927b9add3b979c88a1836b52))
* **agents:** refuse branch deletes, ref writes, worktree changes and prune in the tester's pi refusal list ([#1021](https://github.com/timothymamo/shift2eu/issues/1021)) ([#1022](https://github.com/timothymamo/shift2eu/issues/1022)) ([89b977e](https://github.com/timothymamo/shift2eu/commit/89b977edacc96a61d53242816df36adb7f9a9124))
* **audit:** read secret names and check agent-ci's called AI review workflow ([#986](https://github.com/timothymamo/shift2eu/issues/986), [#1000](https://github.com/timothymamo/shift2eu/issues/1000)) ([#1005](https://github.com/timothymamo/shift2eu/issues/1005)) ([f77bf79](https://github.com/timothymamo/shift2eu/commit/f77bf798143b9da6e5c766ba06cce8b6bd6c5e58))

## [0.20.0](https://github.com/timothymamo/shift2eu/compare/v0.19.0...v0.20.0) (2026-12-14)


### Features

* **audit:** enable the monthly schedule, narrow the App token and self-test the source scan ([#175](https://github.com/timothymamo/shift2eu/issues/175) M3, [#634](https://github.com/timothymamo/shift2eu/issues/634), [#944](https://github.com/timothymamo/shift2eu/issues/944)) ([#960](https://github.com/timothymamo/shift2eu/issues/960)) ([ddbe744](https://github.com/timothymamo/shift2eu/commit/ddbe7449a4b833ca1a62243c6fff7ec24214e7af))
* **jsonreport:** show the plan's minimumStorageGiB in the JSON report ([#870](https://github.com/timothymamo/shift2eu/issues/870)) ([#875](https://github.com/timothymamo/shift2eu/issues/875)) ([ab32aeb](https://github.com/timothymamo/shift2eu/commit/ab32aeb8210e1751eca623d36ca971bf536cb7a9))


### Bug Fixes

* **agents:** no go env file for make, and deny rules for setting GOENV ([#977](https://github.com/timothymamo/shift2eu/issues/977)) ([#988](https://github.com/timothymamo/shift2eu/issues/988)) ([a6acb58](https://github.com/timothymamo/shift2eu/commit/a6acb580b8133db923087f8d12b839d7d5ec61dd))
* **agents:** pi refuses the go command hooks and its quadratic patterns are linear ([#957](https://github.com/timothymamo/shift2eu/issues/957), [#959](https://github.com/timothymamo/shift2eu/issues/959)) ([#982](https://github.com/timothymamo/shift2eu/issues/982)) ([d0fd8aa](https://github.com/timothymamo/shift2eu/commit/d0fd8aa55297037f1f5cf4a17488b4ef320ca488))
* **agents:** refuse installs, guard shared paths and close setter gaps in the refusal lists ([#958](https://github.com/timothymamo/shift2eu/issues/958), [#978](https://github.com/timothymamo/shift2eu/issues/978), [#980](https://github.com/timothymamo/shift2eu/issues/980), [#979](https://github.com/timothymamo/shift2eu/issues/979), [#989](https://github.com/timothymamo/shift2eu/issues/989)) ([#998](https://github.com/timothymamo/shift2eu/issues/998)) ([a57380a](https://github.com/timothymamo/shift2eu/commit/a57380adb3569ec0bcfa2d9dcc73b75b180697a3))
* **audit:** accept the hosted runner's externals link into /opt/runner-cache ([#869](https://github.com/timothymamo/shift2eu/issues/869)) ([#874](https://github.com/timothymamo/shift2eu/issues/874)) ([b4ea85b](https://github.com/timothymamo/shift2eu/commit/b4ea85b01519d9691395b22c6c3b380a4b0d3239))
* **audit:** every gitleaks run refuses post-quantum age private keys ([#975](https://github.com/timothymamo/shift2eu/issues/975)) ([#997](https://github.com/timothymamo/shift2eu/issues/997)) ([b654e83](https://github.com/timothymamo/shift2eu/commit/b654e83500a8d865c7b46c018cfb0cb5c824d543))
* **audit:** file no issue for a previous finding the run reports fixed ([#945](https://github.com/timothymamo/shift2eu/issues/945)) ([#950](https://github.com/timothymamo/shift2eu/issues/950)) ([ab20b1c](https://github.com/timothymamo/shift2eu/commit/ab20b1c5319e806aff798bb3c323137a9ed6bf1d))
* **audit:** lock the upload action's tree and the runner's node before recording them, render % and check /opt ([#863](https://github.com/timothymamo/shift2eu/issues/863), [#882](https://github.com/timothymamo/shift2eu/issues/882)) ([#885](https://github.com/timothymamo/shift2eu/issues/885)) ([1d9ca3a](https://github.com/timothymamo/shift2eu/commit/1d9ca3a0b4a085d1d6c4c611d48224b3a06bae47))
* **audit:** refuse post-quantum age keys, pin a private regression, derive issues from the plan ([#947](https://github.com/timothymamo/shift2eu/issues/947), [#951](https://github.com/timothymamo/shift2eu/issues/951), [#952](https://github.com/timothymamo/shift2eu/issues/952)) ([#961](https://github.com/timothymamo/shift2eu/issues/961)) ([052a323](https://github.com/timothymamo/shift2eu/commit/052a32392fe0e774281920c33e799bf8ffe2f8b3))
* **audit:** revert the narrowed audit App token, the report branch write was refused ([#984](https://github.com/timothymamo/shift2eu/issues/984)) ([#985](https://github.com/timothymamo/shift2eu/issues/985)) ([2a1a62d](https://github.com/timothymamo/shift2eu/commit/2a1a62d8c92f1d7a50c994ddf5e4f04fd300cbc4))
* **ci:** feed grep -q without a pipe in the release-please dry run (SC2337) ([#890](https://github.com/timothymamo/shift2eu/issues/890)) ([d69e534](https://github.com/timothymamo/shift2eu/commit/d69e534638f7acb317cf4589eba450428b010762)), closes [#861](https://github.com/timothymamo/shift2eu/issues/861)
* **deps:** update go modules ([#900](https://github.com/timothymamo/shift2eu/issues/900)) ([e3b9ec1](https://github.com/timothymamo/shift2eu/commit/e3b9ec1606db57af880627a0f9d832f3752f13c3))
* **deps:** update go modules ([#909](https://github.com/timothymamo/shift2eu/issues/909)) ([7a3cba6](https://github.com/timothymamo/shift2eu/commit/7a3cba62a9652138e87f17872bd3daa5856718d7))
* **deps:** update module github.com/chromedp/cdproto to v0.161.7 ([#973](https://github.com/timothymamo/shift2eu/issues/973)) ([eb8c145](https://github.com/timothymamo/shift2eu/commit/eb8c14515533df37dd4cae8b4918f3416849d20a))
* **inventory:** report a never-enabled GCP API as none collected, not as a failed step ([#871](https://github.com/timothymamo/shift2eu/issues/871)) ([#876](https://github.com/timothymamo/shift2eu/issues/876)) ([c27ead5](https://github.com/timothymamo/shift2eu/commit/c27ead540f4d104cbc031464b5eaee26018561f8))
* **inventory:** strip control characters from echoed CLI stderr in the inventory scripts ([#884](https://github.com/timothymamo/shift2eu/issues/884)) ([#889](https://github.com/timothymamo/shift2eu/issues/889)) ([d93931a](https://github.com/timothymamo/shift2eu/commit/d93931a9e5295aa7d73ec5f5a49dd91b07825a46))
* **pi:** make the gh auth status deny pattern linear and drop its cost exception ([#880](https://github.com/timothymamo/shift2eu/issues/880)) ([#888](https://github.com/timothymamo/shift2eu/issues/888)) ([dff7050](https://github.com/timothymamo/shift2eu/commit/dff7050ecb49b665e1e8e40bb0a7e69815729b27))
* **settings:** deny allowed commands that run other commands ([#937](https://github.com/timothymamo/shift2eu/issues/937)) ([#954](https://github.com/timothymamo/shift2eu/issues/954)) ([af7c4ec](https://github.com/timothymamo/shift2eu/commit/af7c4eca09e0da5e74002ed1f5979535bf6945bd))
* **settings:** deny GOFLAGS set without an assignment or export ([#955](https://github.com/timothymamo/shift2eu/issues/955)) ([#964](https://github.com/timothymamo/shift2eu/issues/964)) ([7854734](https://github.com/timothymamo/shift2eu/commit/7854734ddfef72e475a4793baa5a55fae7296ddc))

## [0.19.0](https://github.com/timothymamo/shift2eu/compare/v0.18.0...v0.19.0) (2026-12-04)


### Features

* **catalog:** OVHcloud File Storage and UpCloud's per-plan database minimum storage ([#817](https://github.com/timothymamo/shift2eu/issues/817)) ([#865](https://github.com/timothymamo/shift2eu/issues/865)) ([6a5bd10](https://github.com/timothymamo/shift2eu/commit/6a5bd10bad282a5c8ee3f3671338b7079346d5c1))
* **catalog:** Scaleway X3 ranges in Milan, tier node counts and the stored-GiB too-small reason ([#817](https://github.com/timothymamo/shift2eu/issues/817)) ([#832](https://github.com/timothymamo/shift2eu/issues/832)) ([c5c4d82](https://github.com/timothymamo/shift2eu/commit/c5c4d82960aee46fc81cc45a3aee7e214ba77a5b))
* **estimate:** bill node counts and minimum sizes, and price container registries by stored GiB (issues [#557](https://github.com/timothymamo/shift2eu/issues/557), [#558](https://github.com/timothymamo/shift2eu/issues/558)) ([#824](https://github.com/timothymamo/shift2eu/issues/824)) ([30a4745](https://github.com/timothymamo/shift2eu/commit/30a4745b918413aa8876ed1c149ffadd4012df6f))
* **inventory:** generate the AWS inventory script from the guide (PRD [#828](https://github.com/timothymamo/shift2eu/issues/828) milestone 1) ([#838](https://github.com/timothymamo/shift2eu/issues/838)) ([22d6733](https://github.com/timothymamo/shift2eu/commit/22d67336d1fc32714230a8507886e7d9547e150d))
* **inventory:** generate the GCP and Azure inventory scripts and mark failures alike under bash 3.2 and 5 (PRD [#828](https://github.com/timothymamo/shift2eu/issues/828) milestone 2) ([#854](https://github.com/timothymamo/shift2eu/issues/854)) ([833a326](https://github.com/timothymamo/shift2eu/commit/833a3263a5477eee8cb032933fff4eebcfe829ed))
* **pdf:** group the boxes by issue, list only partial and none details and place the banner per section (PRD [#584](https://github.com/timothymamo/shift2eu/issues/584) milestone 3) ([#855](https://github.com/timothymamo/shift2eu/issues/855)) ([f42cb87](https://github.com/timothymamo/shift2eu/commit/f42cb8739808556650ddeff8a0aca50fecdeee48))
* **site:** ship the inventory scripts in the bundle, link them from the inventory page and check them live (PRD [#828](https://github.com/timothymamo/shift2eu/issues/828) milestone 3) ([#857](https://github.com/timothymamo/shift2eu/issues/857)) ([342ef42](https://github.com/timothymamo/shift2eu/commit/342ef42a781b80617cf09975726adb6829994908))


### Bug Fixes

* **audit:** allow the runner's own externals link to externals.&lt;version&gt; and print its target ([#867](https://github.com/timothymamo/shift2eu/issues/867)) ([#868](https://github.com/timothymamo/shift2eu/issues/868)) ([6167ef1](https://github.com/timothymamo/shift2eu/commit/6167ef1b36e3742f5ce316f8cf2cea1c6439606d))
* **audit:** bind the runner root to the executing Runner.Worker and close issue [#853](https://github.com/timothymamo/shift2eu/issues/853)'s follow-ups ([#856](https://github.com/timothymamo/shift2eu/issues/856)) ([7f79018](https://github.com/timothymamo/shift2eu/commit/7f79018f625bb1518850d72e26c9fbf97f08dc08))
* **audit:** fail closed in the judge, check the upload action before it runs, and name v0.18.0 in check 13 (issues [#813](https://github.com/timothymamo/shift2eu/issues/813), [#826](https://github.com/timothymamo/shift2eu/issues/826)) ([#833](https://github.com/timothymamo/shift2eu/issues/833)) ([6ac7729](https://github.com/timothymamo/shift2eu/commit/6ac77298a4ee88736a33fa8252661b6232dc5536))
* **audit:** pin the record and verify steps line by line, refuse linked node paths, and bound the publish job (issue [#847](https://github.com/timothymamo/shift2eu/issues/847)) ([#851](https://github.com/timothymamo/shift2eu/issues/851)) ([c57cb41](https://github.com/timothymamo/shift2eu/commit/c57cb410eea53879e38ee0e35bc02216d03983dd))
* **audit:** pin the record step's lines, refuse node's third global folder and verify without a temp file (issue [#836](https://github.com/timothymamo/shift2eu/issues/836)) ([#841](https://github.com/timothymamo/shift2eu/issues/841)) ([9ef882e](https://github.com/timothymamo/shift2eu/commit/9ef882eb1675a952b4235250ac22517ed7d7756b))
* **dev:** bound apt-get install's download, start pi offline, and pin Claude Code's tab handling (issues [#819](https://github.com/timothymamo/shift2eu/issues/819), [#830](https://github.com/timothymamo/shift2eu/issues/830)) ([#837](https://github.com/timothymamo/shift2eu/issues/837)) ([e4f2cb6](https://github.com/timothymamo/shift2eu/commit/e4f2cb6d7f455781a26900d3144f37cd95686026))
* **dev:** close issue [#815](https://github.com/timothymamo/shift2eu/issues/815)'s deny-list follow-ups for the pi reviewer and record the open forms ([#827](https://github.com/timothymamo/shift2eu/issues/827)) ([50fcd71](https://github.com/timothymamo/shift2eu/commit/50fcd711ba2937caf2dd3c074442fb936538a4cd))

## [0.18.0](https://github.com/timothymamo/shift2eu/compare/v0.17.0...v0.18.0) (2026-12-02)


### Features

* **cli:** write the assessment as a PDF with --format pdf (PRD [#584](https://github.com/timothymamo/shift2eu/issues/584) M1) ([#695](https://github.com/timothymamo/shift2eu/issues/695)) ([f8a49fd](https://github.com/timothymamo/shift2eu/commit/f8a49fd78a9a434a81b4617c894e9ecd8d06faf3))
* compare the new taxonomy categories across all targets and close PRDs [#552](https://github.com/timothymamo/shift2eu/issues/552) and [#571](https://github.com/timothymamo/shift2eu/issues/571) (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M7) ([#797](https://github.com/timothymamo/shift2eu/issues/797)) ([3dda308](https://github.com/timothymamo/shift2eu/commit/3dda30873d0ac2738c0a4e78f35c002042bebcf8))
* **devenv:** send per-run resources to the local Collector (PRD [#646](https://github.com/timothymamo/shift2eu/issues/646) M2) ([#759](https://github.com/timothymamo/shift2eu/issues/759)) ([3b6ae59](https://github.com/timothymamo/shift2eu/commit/3b6ae598dba5804586fe0b73727329aa19983701))
* **devenv:** send the agents' telemetry to Honeycomb through a local Collector (PRD [#646](https://github.com/timothymamo/shift2eu/issues/646) M1) ([#749](https://github.com/timothymamo/shift2eu/issues/749)) ([883981a](https://github.com/timothymamo/shift2eu/commit/883981ad4405e87af15f180afc77502522ef6a22))
* **devenv:** send the dispatcher's moments to Telegram as a switchable digest (issue [#644](https://github.com/timothymamo/shift2eu/issues/644)) ([#738](https://github.com/timothymamo/shift2eu/issues/738)) ([512864c](https://github.com/timothymamo/shift2eu/commit/512864c2be388236f1df9680daa1077cf5acd678))
* **devenv:** send the Telegram digest as the current state at weekday slots, with immediate blockers (issue [#763](https://github.com/timothymamo/shift2eu/issues/763)) ([#773](https://github.com/timothymamo/shift2eu/issues/773)) ([dbfb136](https://github.com/timothymamo/shift2eu/commit/dbfb136abcec4864ea2b4d44c6e6859c54084d06))
* **devenv:** send the VM's machine metrics through the local Collector (PRD [#646](https://github.com/timothymamo/shift2eu/issues/646) M3) ([#768](https://github.com/timothymamo/shift2eu/issues/768)) ([62dbc9f](https://github.com/timothymamo/shift2eu/commit/62dbc9f08caede37075bc3be7f2bbca549250c9e))
* **dev:** keep the 1Password token out of the VM, Lima and the refresher (PRD [#730](https://github.com/timothymamo/shift2eu/issues/730) M1) ([#741](https://github.com/timothymamo/shift2eu/issues/741)) ([fb403ee](https://github.com/timothymamo/shift2eu/commit/fb403ee74ebbbbaf7a95cdac9632f961f6347939))
* **dev:** run the reviewer on DeepSeek through pi, the releaser on Haiku 5.5 and the AI reviewer on Sonnet 5.5 ([#787](https://github.com/timothymamo/shift2eu/issues/787)) ([c68b00b](https://github.com/timothymamo/shift2eu/commit/c68b00b7e6f1c3ea9409ea64b453964894017785))
* **guide:** classify and size GCP Managed Kafka clusters (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M3) ([#665](https://github.com/timothymamo/shift2eu/issues/665)) ([2cf86bc](https://github.com/timothymamo/shift2eu/commit/2cf86bc9c1d346f2d758a176bde3bde24921bf37))
* **guide:** classify AWS OpenSearch and MSK (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M2) ([#639](https://github.com/timothymamo/shift2eu/issues/639)) ([17aaa57](https://github.com/timothymamo/shift2eu/commit/17aaa5730a1c4cdbfae2f30e8f6a7327160357fb))
* **guide:** classify Azure HDInsight Kafka clusters (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M4) ([#685](https://github.com/timothymamo/shift2eu/issues/685)) ([2995458](https://github.com/timothymamo/shift2eu/commit/29954587b5793e2e1ab107bfad2b1fce142f6982))
* **guide:** classify Azure public DNS zones as network.dns (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M4) ([#714](https://github.com/timothymamo/shift2eu/issues/714)) ([27647cd](https://github.com/timothymamo/shift2eu/commit/27647cd1a26c35419c7f2b0361466ecd8bdd9528))
* **guide:** classify Cloud DNS public managed zones as network.dns (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M3) ([#708](https://github.com/timothymamo/shift2eu/issues/708)) ([9115869](https://github.com/timothymamo/shift2eu/commit/91158692f9751e763622e7a311dc5e1118871ac1))
* **guide:** classify Route 53 public hosted zones as network.dns (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M2) ([#696](https://github.com/timothymamo/shift2eu/issues/696)) ([0f265a5](https://github.com/timothymamo/shift2eu/commit/0f265a5b593fb22b2979397db993db52f72f7e32))
* **ovhcloud:** serve network.dns with the global DNS zone offering and close PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) ([#823](https://github.com/timothymamo/shift2eu/issues/823)) ([a6a06d1](https://github.com/timothymamo/shift2eu/commit/a6a06d1429171c69fa3005971d7486502d3c5dd1))
* **ovhcloud:** serve search.opensearch and messaging.kafka (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M5) ([#686](https://github.com/timothymamo/shift2eu/issues/686)) ([69323bd](https://github.com/timothymamo/shift2eu/commit/69323bdd72a15fd4c2f374cd7ac4d636fb3e4c6e))
* **pdfreport:** style the PDF after the site and add the contact banner (PRD [#584](https://github.com/timothymamo/shift2eu/issues/584) M1b) ([#726](https://github.com/timothymamo/shift2eu/issues/726)) ([f4c6f66](https://github.com/timothymamo/shift2eu/commit/f4c6f6637ce4decaadc05890440af885d5c318fc))
* **pdfreport:** write the PDF report with a standard-library writer ([#678](https://github.com/timothymamo/shift2eu/issues/678)) ([6bddd3f](https://github.com/timothymamo/shift2eu/commit/6bddd3f4119e3d9046356a3c6b8ebd461ca21d2a))
* **scaleway:** serve network.dns with the global Domains and DNS offering (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M6) ([#783](https://github.com/timothymamo/shift2eu/issues/783)) ([08a5aee](https://github.com/timothymamo/shift2eu/commit/08a5aeea56b16abcec6f1b4fc1fa4d712d5637b0))
* **scaleway:** serve the cache, MongoDB, load balancer, topic, serverless container and registry categories (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M6) ([#681](https://github.com/timothymamo/shift2eu/issues/681)) ([f7c2fe9](https://github.com/timothymamo/shift2eu/commit/f7c2fe93d2161f24460455acd0a5dc06524128f1))
* **scaleway:** serve the OpenSearch and Kafka categories (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M7) ([#701](https://github.com/timothymamo/shift2eu/issues/701)) ([ee2f8af](https://github.com/timothymamo/shift2eu/commit/ee2f8afa8e537895e6a78e36689adcba6ff8f6a8))
* **site:** close PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) milestone 4 — the scheduled live check and the first deploy's records ([#631](https://github.com/timothymamo/shift2eu/issues/631)) ([b575c68](https://github.com/timothymamo/shift2eu/commit/b575c682a8db3d96a44df4979dac6ebd633e2c76))
* **upcloud:** serve search.opensearch (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) M6) ([#734](https://github.com/timothymamo/shift2eu/issues/734)) ([3ef8f2f](https://github.com/timothymamo/shift2eu/commit/3ef8f2f622a821404764100a93183bc0db67302c))
* **upcloud:** serve the Valkey, load balancer and File Storage categories (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M7) ([#700](https://github.com/timothymamo/shift2eu/issues/700)) ([9c30bc4](https://github.com/timothymamo/shift2eu/commit/9c30bc4572f538eb8a8a9c515f887dfb346730ae))
* **web:** offer the assessment as the CLI's PDF download on the site (PRD [#584](https://github.com/timothymamo/shift2eu/issues/584) M2) ([ef7e278](https://github.com/timothymamo/shift2eu/commit/ef7e278012092cccadb03f4119cb485d41112b8c))


### Bug Fixes

* **audit:** accept dot-leading path segments in the result schema ([#684](https://github.com/timothymamo/shift2eu/issues/684)) ([f21464a](https://github.com/timothymamo/shift2eu/commit/f21464ac348707f99860d3e2a45f873119fa5f08))
* **audit:** build govulncheck with go.mod's Go, pass trivy only accepted flags, ignore 11 false gitleaks history hits ([#680](https://github.com/timothymamo/shift2eu/issues/680)) ([7cb0ff7](https://github.com/timothymamo/shift2eu/commit/7cb0ff7e8e081b5bcc2cadbe18b24802997f8f58))
* **audit:** each CLI session runs in its own empty directory, and ADR 0040 accepts the CLI's read-only commands (issues [#615](https://github.com/timothymamo/shift2eu/issues/615), [#614](https://github.com/timothymamo/shift2eu/issues/614)) ([#628](https://github.com/timothymamo/shift2eu/issues/628)) ([8a2b401](https://github.com/timothymamo/shift2eu/commit/8a2b4010eac6fb62677a4929e81948b898b25a63))
* **audit:** list Renovate's open pull requests through the pulls endpoint ([#693](https://github.com/timothymamo/shift2eu/issues/693)) ([d296a28](https://github.com/timothymamo/shift2eu/commit/d296a289a49d0bf0d372731a3c703bdba4cfc2c6))
* **audit:** mint the audit App's token with no permission-* input, inheriting the App's grants (issue [#632](https://github.com/timothymamo/shift2eu/issues/632)) ([#633](https://github.com/timothymamo/shift2eu/issues/633)) ([141b4f3](https://github.com/timothymamo/shift2eu/commit/141b4f380b1460fe3c6f0eae66cb7edf4900c518))
* **audit:** probe 5 without refused calls, a git-fetched model job and setup-go cache off (issues [#625](https://github.com/timothymamo/shift2eu/issues/625), [#627](https://github.com/timothymamo/shift2eu/issues/627)) ([#822](https://github.com/timothymamo/shift2eu/issues/822)) ([0567657](https://github.com/timothymamo/shift2eu/commit/0567657e4e8f62a4bd580ab018bc7d38b78d3e96))
* **audit:** strict transcript decoding and PR [#604](https://github.com/timothymamo/shift2eu/issues/604)'s review follow-ups (issues [#599](https://github.com/timothymamo/shift2eu/issues/599), [#616](https://github.com/timothymamo/shift2eu/issues/616)) ([#802](https://github.com/timothymamo/shift2eu/issues/802)) ([432ff0d](https://github.com/timothymamo/shift2eu/commit/432ff0d8d676c17567c257459a182cc0d8573e7b))
* **audit:** the audit's launch records and repairs every GitHub file command, and the model job runs its tools from a root-owned directory (issue [#614](https://github.com/timothymamo/shift2eu/issues/614), part 2) ([#635](https://github.com/timothymamo/shift2eu/issues/635)) ([5ed158a](https://github.com/timothymamo/shift2eu/commit/5ed158a7d5b67617871186ee63f3f4aad4ced5f0))
* **audit:** the publish summary names the failed check, and the workflow passes the reports directory absolutely (issue [#640](https://github.com/timothymamo/shift2eu/issues/640)) ([#651](https://github.com/timothymamo/shift2eu/issues/651)) ([49770e2](https://github.com/timothymamo/shift2eu/commit/49770e2746497d1febae0bf350fc78faa83e84e1))
* **catalog:** December 2026 catalog check ([#805](https://github.com/timothymamo/shift2eu/issues/805)) ([72d9e31](https://github.com/timothymamo/shift2eu/commit/72d9e317130a7cafae57ad08bb79212cd6a04597))
* **catalog:** POP2 is not priced in Milan, and why SSE-OMK is not encryption-at-rest on OVHcloud Block Storage (issues [#806](https://github.com/timothymamo/shift2eu/issues/806), [#807](https://github.com/timothymamo/shift2eu/issues/807)) ([#820](https://github.com/timothymamo/shift2eu/issues/820)) ([14d8777](https://github.com/timothymamo/shift2eu/commit/14d87777a6a117445ca4f2aaa309e9fa0442afea))
* **catalog:** state OVHcloud's included storage, split Scaleway Kafka by node count and mark HA load balancers in the guide ([#778](https://github.com/timothymamo/shift2eu/issues/778)) ([6761ec1](https://github.com/timothymamo/shift2eu/commit/6761ec19a3c79d0e6af2d5db7021aea1b38b75e5))
* **deps:** update go modules ([#811](https://github.com/timothymamo/shift2eu/issues/811)) ([5317f14](https://github.com/timothymamo/shift2eu/commit/5317f14c802ecbfec99716d0f23a237938311c0e))
* **deps:** update module github.com/chromedp/cdproto to v0.160.11 ([#675](https://github.com/timothymamo/shift2eu/issues/675)) ([22a4804](https://github.com/timothymamo/shift2eu/commit/22a48044cbcfbe201e8ec9db6ba92fa619651fa0))
* **deps:** update module github.com/chromedp/cdproto to v0.160.12 ([#719](https://github.com/timothymamo/shift2eu/issues/719)) ([dfd9020](https://github.com/timothymamo/shift2eu/commit/dfd9020e6a8b906db9f100c0af20e743ad7ff463))
* **deps:** update module github.com/chromedp/chromedp to v0.24.1 ([#775](https://github.com/timothymamo/shift2eu/issues/775)) ([ead563f](https://github.com/timothymamo/shift2eu/commit/ead563ff1b215caeaf2231e7b4b329ce4155a115))
* **dev:** deny parity, a structural key-file guard and the pi reviewer's refused writes (issues [#777](https://github.com/timothymamo/shift2eu/issues/777), [#784](https://github.com/timothymamo/shift2eu/issues/784), [#785](https://github.com/timothymamo/shift2eu/issues/785)) ([#810](https://github.com/timothymamo/shift2eu/issues/810)) ([7ae4336](https://github.com/timothymamo/shift2eu/commit/7ae4336eebf5f82d33aba6a5eaa5c4b1d5bbe79d))
* **devenv:** accept Honeycomb ingest keys hc[x]ik_ in vm-telemetry-key ([#765](https://github.com/timothymamo/shift2eu/issues/765)) ([013ead2](https://github.com/timothymamo/shift2eu/commit/013ead22669f0846d3505744f2d7a7cb1fd3e516))
* **devenv:** drop pi 1.7.0's --agent-dir in the tester wrapper (issue [#732](https://github.com/timothymamo/shift2eu/issues/732)) ([#735](https://github.com/timothymamo/shift2eu/issues/735)) ([0b1854a](https://github.com/timothymamo/shift2eu/commit/0b1854afa6b260a840df662d4e0f8a7e319409c4))
* **devenv:** harden the dev environment's deck guard, collector pins, deny rules and build-cache service ([#782](https://github.com/timothymamo/shift2eu/issues/782)) ([63e1a08](https://github.com/timothymamo/shift2eu/commit/63e1a084ef62d359571e4be0497415632edb820f))
* **devenv:** no duplicate digest or blocker when the notifier's state directory fails, and its test gaps (issue [#781](https://github.com/timothymamo/shift2eu/issues/781)) ([#786](https://github.com/timothymamo/shift2eu/issues/786)) ([9c6d419](https://github.com/timothymamo/shift2eu/commit/9c6d419cb988cfb8542615697b89f432c4e95bbe))
* **devenv:** pin the notifier's unit copies, vm-notify, a loud setup test and curl's environment (issue [#743](https://github.com/timothymamo/shift2eu/issues/743)) ([#748](https://github.com/timothymamo/shift2eu/issues/748)) ([f698595](https://github.com/timothymamo/shift2eu/commit/f69859578322263885af77a946b6a8655bc0abff))
* **devenv:** pin the tester's agent = pi and drop the deny extension's lexical glob check ([#691](https://github.com/timothymamo/shift2eu/issues/691)) ([#694](https://github.com/timothymamo/shift2eu/issues/694)) ([2dbd7cc](https://github.com/timothymamo/shift2eu/commit/2dbd7cc545b5ffb09a7d5e165968985af19b47ac))
* **devenv:** pin the tester's pi --session-dir so the project's settings cannot choose it (issue [#717](https://github.com/timothymamo/shift2eu/issues/717)) ([#725](https://github.com/timothymamo/shift2eu/issues/725)) ([287b683](https://github.com/timothymamo/shift2eu/commit/287b6836fd8e934f5eba39656e23846357ea201a))
* **devenv:** remove the seven dead Write deny rules beside their Edit rules (issue [#793](https://github.com/timothymamo/shift2eu/issues/793)) ([#796](https://github.com/timothymamo/shift2eu/issues/796)) ([202045b](https://github.com/timothymamo/shift2eu/commit/202045bb6a5af1f248583dfa8b073c2504db13a9))
* **devenv:** run deck-restart's telemetry switch from DECK_TELEMETRY_SWITCH so the tests never run the VM's copy ([#767](https://github.com/timothymamo/shift2eu/issues/767)) ([7ba7326](https://github.com/timothymamo/shift2eu/commit/7ba7326f9cffa53dac4633cbf65951ade17ae923))
* **devenv:** start the tester from a root-owned copy of its wrapper installed at provisioning (issue [#692](https://github.com/timothymamo/shift2eu/issues/692)) ([#705](https://github.com/timothymamo/shift2eu/issues/705)) ([6720865](https://github.com/timothymamo/shift2eu/commit/672086514b95ac59fcfb66112dd14f402641e702))
* **devenv:** start the tester with only its model credential and fail closed without the deny extension ([#679](https://github.com/timothymamo/shift2eu/issues/679)) ([f4a15ba](https://github.com/timothymamo/shift2eu/commit/f4a15ba92c203b2940647d5faa5f12f0a8bb1d1c))
* **devenv:** start the tester's pi with no project trust and no discovered extension (issue [#702](https://github.com/timothymamo/shift2eu/issues/702)) ([#715](https://github.com/timothymamo/shift2eu/issues/715)) ([b291732](https://github.com/timothymamo/shift2eu/commit/b291732d0a3ec5bfcac28f9761618e96b8613214))
* **devenv:** the otelcol-contrib archive pins and an opt-in Ubuntu security mirror (issues [#790](https://github.com/timothymamo/shift2eu/issues/790), [#791](https://github.com/timothymamo/shift2eu/issues/791)) ([#792](https://github.com/timothymamo/shift2eu/issues/792)) ([02bb80e](https://github.com/timothymamo/shift2eu/commit/02bb80e262324c35a5ae1f48f76acf736d73238d))
* **devenv:** widen the op deny, name only dropped token lines in vm-env, and deny the notifier's systemd routes (issues [#746](https://github.com/timothymamo/shift2eu/issues/746), [#754](https://github.com/timothymamo/shift2eu/issues/754)) ([#752](https://github.com/timothymamo/shift2eu/issues/752)) ([746dcaf](https://github.com/timothymamo/shift2eu/commit/746dcaf62421ab967fe8327e7ee80e8ab6c6e41c))
* **dev:** fit apt's time-out budget in Lima's boot limit and install fd from apt (issues [#794](https://github.com/timothymamo/shift2eu/issues/794), [#800](https://github.com/timothymamo/shift2eu/issues/800)) ([#816](https://github.com/timothymamo/shift2eu/issues/816)) ([bfc58e3](https://github.com/timothymamo/shift2eu/commit/bfc58e3a15092db5e16d0484c9eda4f0618c2287))
* **guide:** legacy Redis Enterprise HA without zones, the Azure namespace rule in the fixture check and the ADR 0046 sentence (issue [#610](https://github.com/timothymamo/shift2eu/issues/610)) ([#624](https://github.com/timothymamo/shift2eu/issues/624)) ([b0affb8](https://github.com/timothymamo/shift2eu/commit/b0affb8c98e5fc9942d4376eaaabeda9c0ff45c1))
* **site:** no Via header from the front, and PR [#619](https://github.com/timothymamo/shift2eu/issues/619)'s and PR [#631](https://github.com/timothymamo/shift2eu/issues/631)'s late review points ([#643](https://github.com/timothymamo/shift2eu/issues/643)) ([03567c0](https://github.com/timothymamo/shift2eu/commit/03567c01d9ab1cada4763a4af631beea5d2badef))

## [0.17.0](https://github.com/timothymamo/shift2eu/compare/v0.16.1...v0.17.0) (2026-11-26)


### Features

* **catalog:** record global offerings and add network.dns (PRD [#581](https://github.com/timothymamo/shift2eu/issues/581) M1) ([#621](https://github.com/timothymamo/shift2eu/issues/621)) ([8afaa14](https://github.com/timothymamo/shift2eu/commit/8afaa14a7987092cd36f34af41181a79cbb65c0e))
* **site:** HSTS on the apex's HTTPS redirect ([#601](https://github.com/timothymamo/shift2eu/issues/601)) ([#618](https://github.com/timothymamo/shift2eu/issues/618)) ([59d19bf](https://github.com/timothymamo/shift2eu/commit/59d19bfb00dce217a1fe5992267041d905f9a265))


### Bug Fixes

* **audit:** probe 5 proves the token's absence without a braced variable (issue [#613](https://github.com/timothymamo/shift2eu/issues/613)) ([#623](https://github.com/timothymamo/shift2eu/issues/623)) ([67be95e](https://github.com/timothymamo/shift2eu/commit/67be95e1e53f45d77ce05f7678b99697d71884dc))
* **make:** dev/worktree.sh resolves branches and main by their full refs (issue [#602](https://github.com/timothymamo/shift2eu/issues/602)) ([#611](https://github.com/timothymamo/shift2eu/issues/611)) ([896864c](https://github.com/timothymamo/shift2eu/commit/896864cdee95ad64aac508f7ebef0b1bdb05be59))

## [0.16.1](https://github.com/timothymamo/shift2eu/compare/v0.16.0...v0.16.1) (2026-11-25)


### Bug Fixes

* **audit:** ask for the permission mode the scrub runs and check the session's init element (issue [#592](https://github.com/timothymamo/shift2eu/issues/592)) ([#604](https://github.com/timothymamo/shift2eu/issues/604)) ([f546f1e](https://github.com/timothymamo/shift2eu/commit/f546f1e957997b090c8c5ca8c68160375eb3bed8))

## [0.16.0](https://github.com/timothymamo/shift2eu/compare/v0.15.0...v0.16.0) (2026-11-25)


### Features

* **guide:** classify AWS caches, MongoDB, load balancers, topics, file shares and registries (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M2) ([#569](https://github.com/timothymamo/shift2eu/issues/569)) ([8e18dc4](https://github.com/timothymamo/shift2eu/commit/8e18dc450131c6db61c8ae82cea578cba6899d81))
* **guide:** classify the new Azure categories (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M4) ([#609](https://github.com/timothymamo/shift2eu/issues/609)) ([f9e7319](https://github.com/timothymamo/shift2eu/commit/f9e7319256432ebe6700e3fa4c1a72a7c64b1d1d))
* **guide:** classify the new GCP categories (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M3) ([#591](https://github.com/timothymamo/shift2eu/issues/591)) ([58add03](https://github.com/timothymamo/shift2eu/commit/58add03c3f0c9cfb91b014f47c78089712cfe3c4))
* **taxonomy:** add search.opensearch and messaging.kafka (PRD [#571](https://github.com/timothymamo/shift2eu/issues/571) milestone 1) ([#593](https://github.com/timothymamo/shift2eu/issues/593)) ([ee2941a](https://github.com/timothymamo/shift2eu/commit/ee2941acc9f3440645a1c2ffdd330c2ac437daaf))


### Bug Fixes

* **audit:** the hardening step removes the stale Docker socket file ([#574](https://github.com/timothymamo/shift2eu/issues/574)) ([#586](https://github.com/timothymamo/shift2eu/issues/586)) ([de628a5](https://github.com/timothymamo/shift2eu/commit/de628a526e6a8ac8acd351bcf8e56ceabd92f3e7))
* **audit:** the preflight reads Claude Code 2.1.332's permission_denied elements and names an unreadable line (issue [#590](https://github.com/timothymamo/shift2eu/issues/590)) ([#594](https://github.com/timothymamo/shift2eu/issues/594)) ([4240cd0](https://github.com/timothymamo/shift2eu/commit/4240cd0387ccc602caf2c84003b51be0b287786f))
* **infra:** the site container asks for the memory Scaleway keeps, and R4 checks the TLS stage's state before removing it (issues [#595](https://github.com/timothymamo/shift2eu/issues/595), [#596](https://github.com/timothymamo/shift2eu/issues/596)) ([#603](https://github.com/timothymamo/shift2eu/issues/603)) ([b441547](https://github.com/timothymamo/shift2eu/commit/b441547c0903e182afbf408617c2fb6f4499a14a))
* **infra:** the site front refuses an empty upstream on a first apply, and PR [#562](https://github.com/timothymamo/shift2eu/issues/562)'s review follow-ups (issue [#566](https://github.com/timothymamo/shift2eu/issues/566)) ([#582](https://github.com/timothymamo/shift2eu/issues/582)) ([d9434c3](https://github.com/timothymamo/shift2eu/commit/d9434c36860104245da678dfacd36f193310d453))

## [0.15.0](https://github.com/timothymamo/shift2eu/compare/v0.14.0...v0.15.0) (2026-11-25)


### Features

* **infra:** front the site with a Caddy Serverless Container, cost pins and no visitor logs (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297)) ([#562](https://github.com/timothymamo/shift2eu/issues/562)) ([333e9db](https://github.com/timothymamo/shift2eu/commit/333e9dbb79b224a6e0a12f591a8f9e5294a311ed))
* **ovhcloud:** serve the cache, MongoDB, load balancer and registry categories (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M5) ([#570](https://github.com/timothymamo/shift2eu/issues/570)) ([dc01e3d](https://github.com/timothymamo/shift2eu/commit/dc01e3d2aaefea3b4c918420033002b09b052b9c))

## [0.14.0](https://github.com/timothymamo/shift2eu/compare/v0.13.0...v0.14.0) (2026-11-25)


### Features

* **ci:** the scheduled security audit's checks job (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) M2, 5c) ([#565](https://github.com/timothymamo/shift2eu/issues/565)) ([5121caa](https://github.com/timothymamo/shift2eu/commit/5121caa904bd81979f27762b18d80547bb3c2bdd))
* **taxonomy:** seven new categories, sharding and udp, memory-matched cache plans (PRD [#552](https://github.com/timothymamo/shift2eu/issues/552) M1) ([#559](https://github.com/timothymamo/shift2eu/issues/559)) ([f63c360](https://github.com/timothymamo/shift2eu/commit/f63c360afefc9f914039d6de973d0d232f9c6960))


### Bug Fixes

* **deps:** update module github.com/chromedp/cdproto to v0.160.9 ([#560](https://github.com/timothymamo/shift2eu/issues/560)) ([08f57b5](https://github.com/timothymamo/shift2eu/commit/08f57b55481873f7b8c5ebde4dd17f736ffa9410))
* **infra:** the TLS stage is created before it is destroyed, R8 recreates it (issue [#541](https://github.com/timothymamo/shift2eu/issues/541)) ([#543](https://github.com/timothymamo/shift2eu/issues/543)) ([61126bd](https://github.com/timothymamo/shift2eu/commit/61126bd838ed54e491917606eada3bdd2da8dbfd))

## [0.13.0](https://github.com/timothymamo/shift2eu/compare/v0.12.0...v0.13.0) (2026-11-24)


### Features

* **audit:** the audit publish program's gh contract and artifact check (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) M2, PR 4a) ([#502](https://github.com/timothymamo/shift2eu/issues/502)) ([5ffdc57](https://github.com/timothymamo/shift2eu/commit/5ffdc57ce2e069d4c122fe4cfe2d036676fab0d8))
* **audit:** the audit publish program's report side (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) M2, PR 4b) ([#518](https://github.com/timothymamo/shift2eu/issues/518)) ([72e2883](https://github.com/timothymamo/shift2eu/commit/72e28834c2c18b8dfba2e642df13976a2da790c7))
* **audit:** the publish program's draft advisories (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) M2, PR 4c) ([#529](https://github.com/timothymamo/shift2eu/issues/529)) ([6571da5](https://github.com/timothymamo/shift2eu/commit/6571da5473be27b504d5ad56a5a63ca1ea225892))
* **audit:** the scheduled audit's preliminaries (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) M2, PR 5a) ([#539](https://github.com/timothymamo/shift2eu/issues/539)) ([13b05b6](https://github.com/timothymamo/shift2eu/commit/13b05b639200f9437ff45e1b55366305a20daaa3))
* **ci:** add the live site check and the edge size budget ([#503](https://github.com/timothymamo/shift2eu/issues/503)) ([e994a58](https://github.com/timothymamo/shift2eu/commit/e994a58077431378a5fcf06d555923d36e0af9ca))
* **ci:** deploy the site to object storage (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) milestone 3, PR A) ([#501](https://github.com/timothymamo/shift2eu/issues/501)) ([b64f651](https://github.com/timothymamo/shift2eu/commit/b64f651c9dec656bab8279d430344df8aebae639))
* **release:** build, smoke-test, attest and publish the site bundle (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) milestone 3, PR C1) ([#510](https://github.com/timothymamo/shift2eu/issues/510)) ([32d610e](https://github.com/timothymamo/shift2eu/commit/32d610e24cd237274fd99c6b928538da813d2ab9))
* **release:** deploy the site and check it live behind SITE_DEPLOY_ENABLED (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) milestone 3, PR C2) ([#521](https://github.com/timothymamo/shift2eu/issues/521)) ([3cedda0](https://github.com/timothymamo/shift2eu/commit/3cedda057fe82de77ee8817101d459bddebbd667))
* **site:** an intro on the Assessment page and an About page (issue [#528](https://github.com/timothymamo/shift2eu/issues/528)) ([#531](https://github.com/timothymamo/shift2eu/issues/531)) ([1707062](https://github.com/timothymamo/shift2eu/commit/1707062dd193429e0d68ca654e101de3f5218ed0))


### Bug Fixes

* **ci:** read the deploy guard's version from the real site footer ([#509](https://github.com/timothymamo/shift2eu/issues/509)) ([e848040](https://github.com/timothymamo/shift2eu/commit/e8480405c0454ecee60bb639e715518996ea5dbc))
* **devenv:** apt timeouts and retries and a configurable Ubuntu mirror ([#498](https://github.com/timothymamo/shift2eu/issues/498)) ([#499](https://github.com/timothymamo/shift2eu/issues/499)) ([8f271fb](https://github.com/timothymamo/shift2eu/commit/8f271fb8a20d2ad08911c5a31158893108800059))
* **devenv:** bound the test/devenv make runs so a hang fails fast ([#512](https://github.com/timothymamo/shift2eu/issues/512)) ([#523](https://github.com/timothymamo/shift2eu/issues/523)) ([b99e0d0](https://github.com/timothymamo/shift2eu/commit/b99e0d04303f23dfdc027858b5a89f5132b8f337))
* **sitecheck:** refuse case-folded and duplicate manifest keys ([#507](https://github.com/timothymamo/shift2eu/issues/507)) ([62168d9](https://github.com/timothymamo/shift2eu/commit/62168d9d2ac1f794cbf03d79b6e75ceb183562cf))

## [0.12.0](https://github.com/timothymamo/shift2eu/compare/v0.11.0...v0.12.0) (2026-11-23)


### Features

* **ci:** add the audit's model-free publish core (PRD [#175](https://github.com/timothymamo/shift2eu/issues/175) milestone 2) ([#491](https://github.com/timothymamo/shift2eu/issues/491)) ([301c698](https://github.com/timothymamo/shift2eu/commit/301c69819fe553935d97139292997909137ab795))
* **ci:** share the Claude Code launcher with the audit, add its launcher, wrapper and sandbox preflight ([#277](https://github.com/timothymamo/shift2eu/issues/277)) ([#486](https://github.com/timothymamo/shift2eu/issues/486)) ([aae360c](https://github.com/timothymamo/shift2eu/commit/aae360c3231b176b4408c975c72c2baa40890961))
* **devenv:** start the Lima VM at boot with a LaunchDaemon of our own, and warn in vm-up about Lima's autostart ([#398](https://github.com/timothymamo/shift2eu/issues/398), [#315](https://github.com/timothymamo/shift2eu/issues/315)) ([#417](https://github.com/timothymamo/shift2eu/issues/417)) ([ca288cd](https://github.com/timothymamo/shift2eu/commit/ca288cd8759bec9d9e9f44e73ecfd703ea597270))
* **infra:** create the site's Scaleway hosting with OpenTofu in infra/site ([#422](https://github.com/timothymamo/shift2eu/issues/422)) ([#433](https://github.com/timothymamo/shift2eu/issues/433)) ([febe6cf](https://github.com/timothymamo/shift2eu/commit/febe6cffc8b2121bbbaa6ad4a91084475c7ed30a))
* **site:** a visual redesign of the site's pages and report ([#373](https://github.com/timothymamo/shift2eu/issues/373)) ([#379](https://github.com/timothymamo/shift2eu/issues/379)) ([20be9a2](https://github.com/timothymamo/shift2eu/commit/20be9a2a7d2e08672ed7f2ac8930568ffa3e7b67))


### Bug Fixes

* **aireview:** pin the Claude Code 2.1.330 integrity ([#428](https://github.com/timothymamo/shift2eu/issues/428)) ([#429](https://github.com/timothymamo/shift2eu/issues/429)) ([75b4149](https://github.com/timothymamo/shift2eu/commit/75b41492ded0ef1a27ac885afd9cbf62a2069adb))
* **browser:** bound the test-browser cleanup's docker rm -f ([#449](https://github.com/timothymamo/shift2eu/issues/449)) ([#481](https://github.com/timothymamo/shift2eu/issues/481)) ([f8963e1](https://github.com/timothymamo/shift2eu/commit/f8963e1896d3a6ce14d8ba7e1feae435344f67ee))
* **browser:** ignore a second signal in test-browser's traps before the cleanup runs ([#473](https://github.com/timothymamo/shift2eu/issues/473)) ([2a2526f](https://github.com/timothymamo/shift2eu/commit/2a2526f1f25c1a8e11056f65caa93afc26db9363))
* **browser:** pin the random DevTools port, a bundle per run, fail early on a dead container ([#423](https://github.com/timothymamo/shift2eu/issues/423)) ([#443](https://github.com/timothymamo/shift2eu/issues/443)) ([400e4dc](https://github.com/timothymamo/shift2eu/commit/400e4dcd2e84e98837bb0f699e8c7ba56961bcc8))
* **deps:** update module github.com/chromedp/cdproto to v0.160.8 ([#462](https://github.com/timothymamo/shift2eu/issues/462)) ([d4367cc](https://github.com/timothymamo/shift2eu/commit/d4367cc78c1560407143f3a6a5c0674c6595c416))
* **devenv:** count VM_ENV entries as typed, hide unset key shapes, one naming rule ([#304](https://github.com/timothymamo/shift2eu/issues/304) [#305](https://github.com/timothymamo/shift2eu/issues/305) [#306](https://github.com/timothymamo/shift2eu/issues/306)) ([#455](https://github.com/timothymamo/shift2eu/issues/455)) ([287892b](https://github.com/timothymamo/shift2eu/commit/287892be25568c2c2550d9c5d4b1f1b97dca525b))
* **devenv:** give the .envrc guard the host guard's file-identity resolver, shared ([#468](https://github.com/timothymamo/shift2eu/issues/468)) ([#472](https://github.com/timothymamo/shift2eu/issues/472)) ([d02df28](https://github.com/timothymamo/shift2eu/commit/d02df280cd2570d33920ef8b979a862c7ef50ab0))
* **devenv:** keep comments out of continued recipe commands for make 3.81 ([#437](https://github.com/timothymamo/shift2eu/issues/437)) ([#441](https://github.com/timothymamo/shift2eu/issues/441)) ([b0e1900](https://github.com/timothymamo/shift2eu/commit/b0e19000955ee9c1fd00f53da18fe8cf714facb5))
* **devenv:** keep the Lima VM's readiness probe off the gh wrapper ([#479](https://github.com/timothymamo/shift2eu/issues/479)) ([#480](https://github.com/timothymamo/shift2eu/issues/480)) ([b668bae](https://github.com/timothymamo/shift2eu/commit/b668baee7ab63722c5cd68bce81afef6dc1dc589))
* **devenv:** refuse the host targets when the credentials' .envrc is read from in or above the workspace ([#402](https://github.com/timothymamo/shift2eu/issues/402)) ([#430](https://github.com/timothymamo/shift2eu/issues/430)) ([289fdc1](https://github.com/timothymamo/shift2eu/commit/289fdc10c214a8e3a6f505ce68cd88661ee18d22))
* **devenv:** resolve the host-clone guard's workspace like the kernel, and keep the refresh's traps quiet under bash 3.2 ([#447](https://github.com/timothymamo/shift2eu/issues/447) [#448](https://github.com/timothymamo/shift2eu/issues/448)) ([#463](https://github.com/timothymamo/shift2eu/issues/463)) ([5e22031](https://github.com/timothymamo/shift2eu/commit/5e22031c20a367a8a3e025931dafff41bb674d76))
* **devenv:** take over a hand-started refresh, refuse foreign launchd jobs, and [#394](https://github.com/timothymamo/shift2eu/issues/394)'s lock cleanup follow-ups ([#407](https://github.com/timothymamo/shift2eu/issues/407)) ([56d8111](https://github.com/timothymamo/shift2eu/commit/56d8111a72a2e1557a92980b457045d51a2a47ee))
* **devenv:** VM_SHELL_ENV on every limactl call, re-set git hooks in vm-up, probe jq in the gate check ([#478](https://github.com/timothymamo/shift2eu/issues/478)) ([281f93a](https://github.com/timothymamo/shift2eu/commit/281f93a29f1f809821b0202caef4f6f29b4b3a99))


### Reverts

* **deps:** pin pi-coding-agent back to 1.5.2 ([#497](https://github.com/timothymamo/shift2eu/issues/497)) ([dba8f02](https://github.com/timothymamo/shift2eu/commit/dba8f02c02e2ff55d18238b57dacab75bfb43ff1))

## [0.11.0](https://github.com/timothymamo/shift2eu/compare/v0.10.1...v0.11.0) (2026-11-20)


### ⚠ BREAKING CHANGES

* shift2eu-server, the HTTP API, is retired and no longer released. Its images up to the last release stay on ghcr.io but get no updates. Run assessments with the CLI or in the browser on the site.

### Bug Fixes

* **aireview:** name CLI and answer errors by constant classes and summarise answered parts in a skip ([#374](https://github.com/timothymamo/shift2eu/issues/374), [#375](https://github.com/timothymamo/shift2eu/issues/375), [#388](https://github.com/timothymamo/shift2eu/issues/388)) ([#400](https://github.com/timothymamo/shift2eu/issues/400)) ([55be1fb](https://github.com/timothymamo/shift2eu/commit/55be1fb7e7e8f96a4e86a6a65e6ba6e7da96a975))
* **devenv:** remove a stale moved-aside refresh lock automatically, and run dev scripts by path ([#394](https://github.com/timothymamo/shift2eu/issues/394)) ([ef514be](https://github.com/timothymamo/shift2eu/commit/ef514beb6e6ac21bfaff598ee7e5c618304b87db))


### Miscellaneous Chores

* stop publishing shift2eu-server, the HTTP API ([#393](https://github.com/timothymamo/shift2eu/issues/393)) ([#401](https://github.com/timothymamo/shift2eu/issues/401)) ([87ea59b](https://github.com/timothymamo/shift2eu/commit/87ea59bb9733b9d1db9a86d62d6d4cbc01619e3f))

## [0.10.1](https://github.com/timothymamo/shift2eu/compare/v0.10.0...v0.10.1) (2026-11-20)


### Bug Fixes

* **aireview:** review a diff over the limit in parts and skip, not fail, what cannot be reviewed ([#367](https://github.com/timothymamo/shift2eu/issues/367), [#376](https://github.com/timothymamo/shift2eu/issues/376)) ([#380](https://github.com/timothymamo/shift2eu/issues/380)) ([47e7951](https://github.com/timothymamo/shift2eu/commit/47e79510ba9aca6bb2aa06fc711297ab7c35ab50))
* **test:** let the chromedp import check run on an empty module cache ([#391](https://github.com/timothymamo/shift2eu/issues/391)) ([#392](https://github.com/timothymamo/shift2eu/issues/392)) ([7b85582](https://github.com/timothymamo/shift2eu/commit/7b8558213257d2cd8b6868754b6c1eedf03747bb))

## [0.10.0](https://github.com/timothymamo/shift2eu/compare/v0.9.0...v0.10.0) (2026-11-20)


### Features

* **site:** the site's pages, CSP, Trusted Types and a browser smoke test (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) M2) ([#359](https://github.com/timothymamo/shift2eu/issues/359)) ([54f121f](https://github.com/timothymamo/shift2eu/commit/54f121f9dd5dd444226d61ad73cc9c8e8831b4e7))
* **web:** run the assessment in WebAssembly, with an HTML report (PRD [#297](https://github.com/timothymamo/shift2eu/issues/297) M1) ([#339](https://github.com/timothymamo/shift2eu/issues/339)) ([41243e2](https://github.com/timothymamo/shift2eu/commit/41243e26fa8c24117adaa2e81e20b29b3fccb377))


### Bug Fixes

* **aireview:** keep code names and the decoder's message out of the AI reviewer's findings and log ([#371](https://github.com/timothymamo/shift2eu/issues/371)) ([afc3b9d](https://github.com/timothymamo/shift2eu/commit/afc3b9def62d3e255909ad3367e3a0ecf3e604c4))
* **aireview:** round 3 of the AI reviewer's fixes ([#301](https://github.com/timothymamo/shift2eu/issues/301), [#302](https://github.com/timothymamo/shift2eu/issues/302), [#303](https://github.com/timothymamo/shift2eu/issues/303), [#316](https://github.com/timothymamo/shift2eu/issues/316), [#324](https://github.com/timothymamo/shift2eu/issues/324)) ([#338](https://github.com/timothymamo/shift2eu/issues/338)) ([5c69c78](https://github.com/timothymamo/shift2eu/commit/5c69c78857e15a69552bee65027369ae86bf85fe))
* **aireview:** round 4 of the AI reviewer's fixes ([#341](https://github.com/timothymamo/shift2eu/issues/341), [#342](https://github.com/timothymamo/shift2eu/issues/342), [#343](https://github.com/timothymamo/shift2eu/issues/343), [#344](https://github.com/timothymamo/shift2eu/issues/344)) ([#358](https://github.com/timothymamo/shift2eu/issues/358)) ([0fa2a56](https://github.com/timothymamo/shift2eu/commit/0fa2a56a949e77a7722cc32ea672f8db02956976))
* **devenv:** the agents App key under a separate macOS account ([#227](https://github.com/timothymamo/shift2eu/issues/227)) ([#353](https://github.com/timothymamo/shift2eu/issues/353)) ([edf8d00](https://github.com/timothymamo/shift2eu/commit/edf8d004c43394aa01441e4d340bd16ac497641b))
* **devenv:** token mint part 2 ([#262](https://github.com/timothymamo/shift2eu/issues/262), [#263](https://github.com/timothymamo/shift2eu/issues/263), [#264](https://github.com/timothymamo/shift2eu/issues/264), [#242](https://github.com/timothymamo/shift2eu/issues/242), [#319](https://github.com/timothymamo/shift2eu/issues/319), [#320](https://github.com/timothymamo/shift2eu/issues/320)) ([#333](https://github.com/timothymamo/shift2eu/issues/333)) ([81e6dd5](https://github.com/timothymamo/shift2eu/commit/81e6dd572032b2a29dbfd5c27e734b04477de469))

## [0.9.0](https://github.com/timothymamo/shift2eu/compare/v0.8.1...v0.9.0) (2026-11-19)


### ⚠ BREAKING CHANGES

* **jsonreport:** shift2eu assess --format json now writes schemaVersion 3 by default: a total whose estimated count is 0 has no amount key. Pass --schema-version 2 for the previous document. The HTTP API's /v1/assessments still answers schemaVersion 2 unless the request asks for 3.

### Features

* **jsonreport:** write schemaVersion 3, with no amount when nothing is estimated ([#307](https://github.com/timothymamo/shift2eu/issues/307)) ([#322](https://github.com/timothymamo/shift2eu/issues/322)) ([6a6acc4](https://github.com/timothymamo/shift2eu/commit/6a6acc47a9fc29c913c40b59c646c42a5cb2343e))


### Bug Fixes

* **devenv:** keep one refresher on a contested stale lock and kill the sleep in the trap window ([#288](https://github.com/timothymamo/shift2eu/issues/288), [#289](https://github.com/timothymamo/shift2eu/issues/289)) ([#317](https://github.com/timothymamo/shift2eu/issues/317)) ([1f82cbf](https://github.com/timothymamo/shift2eu/commit/1f82cbf07d61483cf1f94686ab5d2b6646b69014))
* **devenv:** run every host target only from the host clone ([#227](https://github.com/timothymamo/shift2eu/issues/227) part 1) ([#323](https://github.com/timothymamo/shift2eu/issues/323)) ([e8b8df1](https://github.com/timothymamo/shift2eu/commit/e8b8df129c6b59e14713d2e70eefbfb439fa6015))
* **scaleway:** list Kubernetes Kapsule Dedicated in it-mil ([#325](https://github.com/timothymamo/shift2eu/issues/325)) ([5f77772](https://github.com/timothymamo/shift2eu/commit/5f77772a26c1e82d082b1c0de2e9b149ea49abaa))

## [0.8.1](https://github.com/timothymamo/shift2eu/compare/v0.8.0...v0.8.1) (2026-11-19)


### Bug Fixes

* **aireview:** keep a review with one bad category, count findings plainly, and pin the CLI outcome ([#295](https://github.com/timothymamo/shift2eu/issues/295)) ([f645a30](https://github.com/timothymamo/shift2eu/commit/f645a30e5cfb552cb54f38316e7eea0ef147bb84))
* **devenv:** check LIMA_INSTANCE on every target and start an existing VM without template:default ([#252](https://github.com/timothymamo/shift2eu/issues/252), [#254](https://github.com/timothymamo/shift2eu/issues/254)) ([#312](https://github.com/timothymamo/shift2eu/issues/312)) ([f853a5e](https://github.com/timothymamo/shift2eu/commit/f853a5e302b34b13084a528a5fd2b1b84fbdd0bc))
* **devenv:** harden vm-env and vm-env-check ([#268](https://github.com/timothymamo/shift2eu/issues/268), [#259](https://github.com/timothymamo/shift2eu/issues/259)) ([#296](https://github.com/timothymamo/shift2eu/issues/296)) ([ff3a754](https://github.com/timothymamo/shift2eu/commit/ff3a754bfb3aba206cdc6bfc4f46fcf8753c2161))
* **estimate:** say "not offered in &lt;region&gt;", and print no amount when nothing is estimated ([#299](https://github.com/timothymamo/shift2eu/issues/299)) ([1268c6c](https://github.com/timothymamo/shift2eu/commit/1268c6c32218a4a366efec6285374be1a59e4363))

## [0.8.0](https://github.com/timothymamo/shift2eu/compare/v0.7.0...v0.8.0) (2026-11-19)


### Features

* **aireview:** review pull requests with an AI reviewer that only comments (PRD [#161](https://github.com/timothymamo/shift2eu/issues/161) M4) ([#272](https://github.com/timothymamo/shift2eu/issues/272)) ([452c9f6](https://github.com/timothymamo/shift2eu/commit/452c9f68e4a023fcde1631f7c7250280205e01d0))


### Bug Fixes

* **devenv:** make the flaky devenv tests deterministic and fix the refresh lock takeover race ([#286](https://github.com/timothymamo/shift2eu/issues/286)) ([07f144a](https://github.com/timothymamo/shift2eu/commit/07f144a29c9c05449804a3f972711dab9ff7c36e))

## [0.7.0](https://github.com/timothymamo/shift2eu/compare/v0.6.0...v0.7.0) (2026-11-18)


### Features

* **devenv:** set the VM's CPUs, memory, disk and SSH port from make vm-up ([#228](https://github.com/timothymamo/shift2eu/issues/228)) ([#257](https://github.com/timothymamo/shift2eu/issues/257)) ([32c6760](https://github.com/timothymamo/shift2eu/commit/32c6760b9b82ad18597a0d37f7298d83b22eb026))
* **devenv:** vm-init sets default_dir, deck-restart reloads drop-ins, vm-env refuses missing credentials ([#234](https://github.com/timothymamo/shift2eu/issues/234)) ([#256](https://github.com/timothymamo/shift2eu/issues/256)) ([7095f01](https://github.com/timothymamo/shift2eu/commit/7095f01e4913f8fddcb400ad0ff135b43de54b3d))
* **estimate:** say when a plan's storage is not included ([#226](https://github.com/timothymamo/shift2eu/issues/226)) ([#266](https://github.com/timothymamo/shift2eu/issues/266)) ([8693f83](https://github.com/timothymamo/shift2eu/commit/8693f83c504c8d7bf8bad97c33b58486718ad781))


### Bug Fixes

* **devenv:** apply the agents App's bot identity to the VM's git when the token mint writes it ([#261](https://github.com/timothymamo/shift2eu/issues/261)) ([9d3700f](https://github.com/timothymamo/shift2eu/commit/9d3700f333dbae01ec5768602b6eeeba2a1765b5))
* **devenv:** make vm-create check the credentials before it creates the VM ([#258](https://github.com/timothymamo/shift2eu/issues/258)) ([#265](https://github.com/timothymamo/shift2eu/issues/265)) ([7eee61b](https://github.com/timothymamo/shift2eu/commit/7eee61b1d5a5dbfb36842365e528ad388d1b9276))
* **devenv:** make vm-up refuse a Broken or unknown Lima instance ([#237](https://github.com/timothymamo/shift2eu/issues/237)) ([#250](https://github.com/timothymamo/shift2eu/issues/250)) ([d0ecc21](https://github.com/timothymamo/shift2eu/commit/d0ecc213a3362276f76b9bea45e124637427e7d8))

## [0.6.0](https://github.com/timothymamo/shift2eu/compare/v0.5.0...v0.6.0) (2026-11-17)


### Features

* **assessment:** workloads, blocker notes and the source cost (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M7) ([#217](https://github.com/timothymamo/shift2eu/issues/217)) ([0bcba5e](https://github.com/timothymamo/shift2eu/commit/0bcba5e0144de3911fa47aeb1e8e46f3fe418042))
* **catalog:** optional fixed monthly fee per offering for Kubernetes control planes ([#205](https://github.com/timothymamo/shift2eu/issues/205)) ([#209](https://github.com/timothymamo/shift2eu/issues/209)) ([3319b6f](https://github.com/timothymamo/shift2eu/commit/3319b6f99aec436f6f2d6f0eef3cdfa982e253a7))
* **catalog:** plans, prices and a default region in target snapshot format v2 (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M2) ([#200](https://github.com/timothymamo/shift2eu/issues/200)) ([ae0fd8d](https://github.com/timothymamo/shift2eu/commit/ae0fd8de24e469287fdaf3175df4390279b59348))
* **catalog:** price or explain extra storage for OVHcloud and Scaleway ([#219](https://github.com/timothymamo/shift2eu/issues/219)) ([#225](https://github.com/timothymamo/shift2eu/issues/225)) ([b728e28](https://github.com/timothymamo/shift2eu/commit/b728e287ed3f502831bca5137b448899695d40ad))
* **devenv:** agents App token plumbing and bot identity (PRD [#161](https://github.com/timothymamo/shift2eu/issues/161) M1) ([#224](https://github.com/timothymamo/shift2eu/issues/224)) ([bbb7c94](https://github.com/timothymamo/shift2eu/commit/bbb7c947953c53f8cbce72c2aa8ed97e38204d38))
* **devenv:** gate checks, CODEOWNERS, skills and docs (PRD [#161](https://github.com/timothymamo/shift2eu/issues/161) M2) ([#239](https://github.com/timothymamo/shift2eu/issues/239)) ([998dc2f](https://github.com/timothymamo/shift2eu/commit/998dc2f549b1b653cf9591203202ab77da6f3ce8))
* **estimate:** honour UpCloud's 672-hour monthly billing cap ([#218](https://github.com/timothymamo/shift2eu/issues/218)) ([#221](https://github.com/timothymamo/shift2eu/issues/221)) ([783ff0c](https://github.com/timothymamo/shift2eu/commit/783ff0c1c7ffcefc32def232a1a8fc3ceb463dc8))
* **estimate:** plan matching, monthly estimates and regions (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M6) ([#214](https://github.com/timothymamo/shift2eu/issues/214)) ([d4ffb08](https://github.com/timothymamo/shift2eu/commit/d4ffb0892daea1d820120d2d96cdbf7ae1e58956))
* **examples:** examples, docs and e2e for sizes, workloads and estimates (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M9) ([#238](https://github.com/timothymamo/shift2eu/issues/238)) ([cc7bb27](https://github.com/timothymamo/shift2eu/commit/cc7bb2747b9833e42fc6e056427d78f838f835a5))
* **inventory:** inventory format version 2 (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) milestone 1) ([#199](https://github.com/timothymamo/shift2eu/issues/199)) ([a5af276](https://github.com/timothymamo/shift2eu/commit/a5af276b9db203ea5ac4d5ee3b5ac74213636cee))
* **ovhcloud:** plans and monthly EUR prices in the catalog snapshot (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M3) ([#203](https://github.com/timothymamo/shift2eu/issues/203)) ([979281e](https://github.com/timothymamo/shift2eu/commit/979281e99124cb81e5c4069510188c423cea0b1c))
* **report:** estimates, workloads and region options in the reports, CLI and API (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M8) ([#222](https://github.com/timothymamo/shift2eu/issues/222)) ([c7dac77](https://github.com/timothymamo/shift2eu/commit/c7dac775b7b9041cd1c496586693232114c99245))
* **scaleway:** plans and monthly EUR prices in the catalog snapshot (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M4) ([#208](https://github.com/timothymamo/shift2eu/issues/208)) ([e57025f](https://github.com/timothymamo/shift2eu/commit/e57025f0b03502e1c92177f2ab3661b1d0129ecc))
* **upcloud:** plans and monthly EUR prices in the catalog snapshot (PRD [#190](https://github.com/timothymamo/shift2eu/issues/190) M5) ([#210](https://github.com/timothymamo/shift2eu/issues/210)) ([5c585bf](https://github.com/timothymamo/shift2eu/commit/5c585bf4024c6ff457523925f0a23fa4bec6b5e2))


### Bug Fixes

* **devenv:** accept GitHub's new App installation token format ([#233](https://github.com/timothymamo/shift2eu/issues/233)) ([c641f78](https://github.com/timothymamo/shift2eu/commit/c641f7888bd642f2044396b8ec8d1312591eac25))
* **lint:** count only a go.mod that is no directory as a nested module root ([#207](https://github.com/timothymamo/shift2eu/issues/207)) ([#215](https://github.com/timothymamo/shift2eu/issues/215)) ([ca30939](https://github.com/timothymamo/shift2eu/commit/ca30939b13067f7ec240c8751b5f42f9099f54e6))

## [0.5.0](https://github.com/timothymamo/shift2eu/compare/v0.4.0...v0.5.0) (2026-11-13)


### Features

* **taxonomy:** separate bare-metal servers from virtual machines ([#187](https://github.com/timothymamo/shift2eu/issues/187)) ([efd7496](https://github.com/timothymamo/shift2eu/commit/efd74964bd4ab0b6fae06bc8284dc1a5cf0136d9))


### Bug Fixes

* **lint:** make make check pass on main again ([#177](https://github.com/timothymamo/shift2eu/issues/177)) ([#180](https://github.com/timothymamo/shift2eu/issues/180)) ([a9573fd](https://github.com/timothymamo/shift2eu/commit/a9573fdf0a66230cb0e64e98d60585fd8e81504c))

## [0.4.0](https://github.com/timothymamo/shift2eu/compare/v0.3.0...v0.4.0) (2026-11-13)


### Features

* **openapi:** publish a bundled OpenAPI document with each release ([#139](https://github.com/timothymamo/shift2eu/issues/139)) ([#170](https://github.com/timothymamo/shift2eu/issues/170)) ([1616951](https://github.com/timothymamo/shift2eu/commit/1616951943429f0ad8b016db4edb243607e669f0))

## [0.3.0](https://github.com/timothymamo/shift2eu/compare/v0.2.0...v0.3.0) (2026-11-12)


### Features

* **dev:** set the deck's default_command for new agents in make vm-init ([#135](https://github.com/timothymamo/shift2eu/issues/135)) ([60b0e07](https://github.com/timothymamo/shift2eu/commit/60b0e0757566d743b8d0e23dc90e2eb874f12ff1)), closes [#134](https://github.com/timothymamo/shift2eu/issues/134)
* **dev:** set up a recreated VM with make vm-init and vm-create ([#131](https://github.com/timothymamo/shift2eu/issues/131)) ([0cff76f](https://github.com/timothymamo/shift2eu/commit/0cff76f47d048da7f8dafad5a4491bf756c7f9ab))
* **release:** ship shift2eu-server in its own release archives ([#162](https://github.com/timothymamo/shift2eu/issues/162)) ([1189e9d](https://github.com/timothymamo/shift2eu/commit/1189e9d7d27b1d34abc35447b5701f3038d8dc1a))
* **release:** ship shift2eu-server with GoReleaser and as a signed image (PRD [#103](https://github.com/timothymamo/shift2eu/issues/103) M4) ([#140](https://github.com/timothymamo/shift2eu/issues/140)) ([0c5e067](https://github.com/timothymamo/shift2eu/commit/0c5e067361c304a05441e3a5ca3f2157375a95cd))


### Bug Fixes

* **dev:** drop allow rules whose wildcard lets git and make options through ([#133](https://github.com/timothymamo/shift2eu/issues/133)) ([ae70409](https://github.com/timothymamo/shift2eu/commit/ae70409dd18134f412b01f32e22cc79b954c8b9a)), closes [#132](https://github.com/timothymamo/shift2eu/issues/132)
* **lint:** forbid process execution and environment reads in the composition roots ([#111](https://github.com/timothymamo/shift2eu/issues/111)) ([#150](https://github.com/timothymamo/shift2eu/issues/150)) ([064b9da](https://github.com/timothymamo/shift2eu/commit/064b9da598e2a621c7cfd1c14df038ef4e5336eb))
* **lint:** make adapters-are-built-in-cmd fire and guard every depguard rule against shadowing ([#119](https://github.com/timothymamo/shift2eu/issues/119)) ([#143](https://github.com/timothymamo/shift2eu/issues/143)) ([f13e4e3](https://github.com/timothymamo/shift2eu/commit/f13e4e32791a9f559225789d845e1b6bde572809))
* **lint:** make app-tests-use-fakes-not-adapters a strict allow list ([#144](https://github.com/timothymamo/shift2eu/issues/144)) ([#154](https://github.com/timothymamo/shift2eu/issues/154)) ([da346a8](https://github.com/timothymamo/shift2eu/commit/da346a8054f98305524bb868b60c32d1714fcae0))
